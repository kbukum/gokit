package rabbitmq

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/kbukum/gokit/messaging"
)

// errDeliveriesClosed reports that the broker closed the delivery stream while
// the consumer was neither canceled nor closed — an abnormal channel/connection
// drop that must not be reported as a clean, success-shaped termination. Its
// message includes "connection closed" so messaging.IsConnectionError classifies
// it as a retryable connection failure.
var errDeliveriesClosed = errors.New("rabbitmq: consume connection closed")

// Consumer consumes messages from RabbitMQ.
type Consumer struct {
	conn   rabbitConn
	ch     rabbitChannel
	dial   func(Config) (rabbitConn, error)
	cfg    Config
	topic  string
	queue  string
	mu     sync.Mutex
	closed bool
}

var _ messaging.Consumer = (*Consumer)(nil)

// NewConsumer creates a lazy RabbitMQ consumer for topic. It connects on Consume.
func NewConsumer(cfg Config, topic string) (*Consumer, error) {
	cfg.ApplyDefaults()
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if err := messaging.ValidateTopic(topic); err != nil {
		return nil, err
	}
	queue := consumerQueue(cfg, topic)
	// Without an exchange publishers route to the topic queue only, so another queue would never receive.
	if cfg.Exchange == "" && queue != topicQueue(cfg, topic) {
		return nil, fmt.Errorf("rabbitmq: queue_name and consumer groups need an exchange")
	}
	return &Consumer{cfg: cfg, topic: topic, queue: queue, dial: defaultDialRabbit}, nil
}

func (c *Consumer) ensureChannel() (rabbitChannel, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil, messaging.ErrClosed
	}
	if c.ch != nil {
		return c.ch, nil
	}
	if c.dial == nil {
		c.dial = defaultDialRabbit
	}
	conn, err := c.dial(c.cfg)
	if err != nil {
		return nil, redactError("rabbitmq consumer connect", err)
	}
	ch, err := conn.Channel()
	if err != nil {
		return nil, errors.Join(redactError("rabbitmq consumer channel", err), conn.Close())
	}
	if err := declareExchange(ch, c.cfg); err != nil {
		return nil, errors.Join(err, ch.Close(), conn.Close())
	}
	if _, err := ch.QueueDeclare(c.queue, true, false, false, false, nil); err != nil {
		return nil, errors.Join(fmt.Errorf("rabbitmq declare queue: %w", err), ch.Close(), conn.Close())
	}
	if err := bindQueue(ch, c.cfg, c.queue, routingKey(c.cfg, c.topic)); err != nil {
		return nil, errors.Join(err, ch.Close(), conn.Close())
	}
	c.conn = conn
	c.ch = ch
	return ch, nil
}

// Consume handles messages until ctx is canceled or the channel fails, which reconnects on the next call.
// A handled message is acknowledged. A failed one is requeued, so it is never dropped; a redelivery waits
// RequeueDelay first. An error wrapping [messaging.ErrTerminal] rejects the message without requeue, which the
// queue's dead-letter exchange receives if it has one. Handlers report their own errors.
func (c *Consumer) Consume(ctx context.Context, handler messaging.MessageHandler) (err error) {
	ch, err := c.ensureChannel()
	if err != nil {
		return err
	}
	// Closing the channel requeues whatever was delivered but not acknowledged.
	defer func() { err = errors.Join(err, c.discard(ch)) }()
	if c.cfg.PrefetchCount > 0 {
		if qosErr := ch.Qos(c.cfg.PrefetchCount, 0, false); qosErr != nil {
			return fmt.Errorf("rabbitmq qos: %w", qosErr)
		}
	}
	deliveries, err := ch.ConsumeWithContext(ctx, c.queue, "", c.cfg.AutoAck, false, false, false, nil)
	if err != nil {
		if c.isClosed() {
			return messaging.ErrClosed
		}
		return fmt.Errorf("rabbitmq consume: %w", err)
	}
	for delivery := range deliveries {
		headers := make(map[string]string, len(delivery.Headers))
		for key, value := range delivery.Headers {
			headers[key] = fmt.Sprint(value)
		}
		domain := messaging.Message{
			Key:       headers["message-key"],
			Payload:   delivery.Body,
			Topic:     c.topic,
			Timestamp: delivery.Timestamp,
			Headers:   headers,
		}
		handlerErr := handler(ctx, domain)
		if c.cfg.AutoAck {
			continue
		}
		if err := c.settle(ctx, delivery, handlerErr); err != nil {
			return err
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if c.isClosed() {
		return messaging.ErrClosed
	}
	return fmt.Errorf("rabbitmq consume: %w", errDeliveriesClosed)
}

func (c *Consumer) settle(ctx context.Context, delivery amqp.Delivery, handlerErr error) error {
	if handlerErr == nil {
		if err := delivery.Ack(false); err != nil {
			return fmt.Errorf("rabbitmq ack: %w", err)
		}
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	requeue := !errors.Is(handlerErr, messaging.ErrTerminal)
	if requeue && delivery.Redelivered {
		timer := time.NewTimer(mustDuration(c.cfg.RequeueDelay))
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
		}
	}
	if err := delivery.Nack(false, requeue); err != nil {
		return errors.Join(handlerErr, fmt.Errorf("rabbitmq nack: %w", err))
	}
	return nil
}

// discard closes ch and its connection unless Close already did.
func (c *Consumer) discard(ch rabbitChannel) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ch != ch {
		return nil
	}
	return c.closeLocked()
}

func (c *Consumer) closeLocked() error {
	var chErr, connErr error
	if c.ch != nil {
		chErr = closeQuietly(c.ch.Close())
		c.ch = nil
	}
	if c.conn != nil {
		connErr = closeQuietly(c.conn.Close())
		c.conn = nil
	}
	return errors.Join(chErr, connErr)
}

// Topic returns the subscribed topic.
func (c *Consumer) Topic() string { return c.topic }

// Close closes the channel and connection.
func (c *Consumer) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil
	}
	c.closed = true
	return c.closeLocked()
}

func (c *Consumer) isClosed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closed
}
