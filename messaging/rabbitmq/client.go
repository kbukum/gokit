package rabbitmq

import (
	"context"
	"errors"
	"fmt"

	amqp "github.com/rabbitmq/amqp091-go"
)

type rabbitConn interface {
	Channel() (rabbitChannel, error)
	Close() error
}

type rabbitChannel interface {
	ExchangeDeclare(name, kind string, durable, autoDelete, internal, noWait bool, args amqp.Table) error
	QueueDeclare(name string, durable, autoDelete, exclusive, noWait bool, args amqp.Table) (amqp.Queue, error)
	QueueBind(name, key, exchange string, noWait bool, args amqp.Table) error
	// Publish sends a mandatory publishing and waits for the broker to confirm it.
	Publish(ctx context.Context, exchange, key string, msg amqp.Publishing) error
	Qos(prefetchCount, prefetchSize int, global bool) error
	ConsumeWithContext(ctx context.Context, queue, consumer string, autoAck, exclusive, noLocal, noWait bool, args amqp.Table) (<-chan amqp.Delivery, error)
	Close() error
}

var (
	errUnroutable     = errors.New("rabbitmq: message is not routable to any queue")
	errNotConfirmed   = errors.New("rabbitmq: broker did not confirm the message")
	errChannelInvalid = errors.New("rabbitmq: channel cannot confirm publishings")
)

type amqpConnAdapter struct{ conn *amqp.Connection }

// amqpChannelAdapter is used by one publisher at a time; publishing switches it to confirm mode.
type amqpChannelAdapter struct {
	ch      *amqp.Channel
	returns chan amqp.Return
}

func (c amqpConnAdapter) Channel() (rabbitChannel, error) {
	ch, err := c.conn.Channel()
	if err != nil {
		return nil, err
	}
	return &amqpChannelAdapter{ch: ch}, nil
}
func (c amqpConnAdapter) Close() error { return c.conn.Close() }

func (c *amqpChannelAdapter) ExchangeDeclare(name, kind string, durable, autoDelete, internal, noWait bool, args amqp.Table) error {
	return c.ch.ExchangeDeclare(name, kind, durable, autoDelete, internal, noWait, args)
}

func (c *amqpChannelAdapter) QueueDeclare(name string, durable, autoDelete, exclusive, noWait bool, args amqp.Table) (amqp.Queue, error) {
	return c.ch.QueueDeclare(name, durable, autoDelete, exclusive, noWait, args)
}

func (c *amqpChannelAdapter) QueueBind(name, key, exchange string, noWait bool, args amqp.Table) error {
	return c.ch.QueueBind(name, key, exchange, noWait, args)
}

func (c *amqpChannelAdapter) Publish(ctx context.Context, exchange, key string, msg amqp.Publishing) error {
	if c.returns == nil {
		if err := c.ch.Confirm(false); err != nil {
			return errors.Join(errChannelInvalid, err)
		}
		// The broker sends a return before the confirmation of the same publishing, so one buffered slot is enough.
		c.returns = c.ch.NotifyReturn(make(chan amqp.Return, 1))
	}
	confirmation, err := c.ch.PublishWithDeferredConfirmWithContext(ctx, exchange, key, true, false, msg)
	if err != nil {
		return err
	}
	acked, err := confirmation.WaitContext(ctx)
	if err != nil {
		return errors.Join(errNotConfirmed, err)
	}
	select {
	case returned, ok := <-c.returns:
		if ok {
			return fmt.Errorf("%w: %s", errUnroutable, returned.ReplyText)
		}
	default:
	}
	if !acked {
		return errNotConfirmed
	}
	return nil
}

func (c *amqpChannelAdapter) Qos(prefetchCount, prefetchSize int, global bool) error {
	return c.ch.Qos(prefetchCount, prefetchSize, global)
}

func (c *amqpChannelAdapter) ConsumeWithContext(ctx context.Context, queue, consumer string, autoAck, exclusive, noLocal, noWait bool, args amqp.Table) (<-chan amqp.Delivery, error) {
	return c.ch.ConsumeWithContext(ctx, queue, consumer, autoAck, exclusive, noLocal, noWait, args)
}
func (c *amqpChannelAdapter) Close() error { return c.ch.Close() }

func defaultDialRabbit(cfg Config) (rabbitConn, error) {
	conn, err := dial(cfg)
	if err != nil {
		return nil, err
	}
	return amqpConnAdapter{conn: conn}, nil
}
