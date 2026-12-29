package consumer

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
	"time"

	kafkago "github.com/segmentio/kafka-go"

	"github.com/kbukum/gokit/logging"
	"github.com/kbukum/gokit/messaging"
	"github.com/kbukum/gokit/messaging/kafka"
	"github.com/kbukum/gokit/resilience"
	"github.com/kbukum/gokit/util"
)

// Consumer wraps a kafka-go Reader with TLS/SASL, backoff, and gokit logging.
type Consumer struct {
	reader         kafkaReader
	topic          string
	groupID        string
	log            *logging.Logger
	failures       int
	errCount       *atomic.Int64 // tracks kafka-go internal error count for rate-limiting
	commitStrategy messaging.CommitStrategy
	clock          util.TimerClock
	closed         chan struct{}
	closeOnce      sync.Once
	// retrying is the last handler failure while its message is retried.
	retrying atomic.Pointer[error]
}

var _ messaging.ConsumerStatus = (*Consumer)(nil)

// NewConsumer creates a new Kafka consumer for a single topic.
func NewConsumer(common messaging.Config, cfg kafka.Config, topic string, log *logging.Logger) (*Consumer, error) {
	common.ApplyDefaults()
	if err := common.Validate(); err != nil {
		return nil, fmt.Errorf("kafka consumer common config: %w", err)
	}
	if !common.IsEnabled() {
		return nil, fmt.Errorf("kafka consumer: messaging is disabled")
	}
	if err := kafka.ValidateCommonConsumer(common); err != nil {
		return nil, err
	}
	cfg.ApplyDefaults()

	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("kafka consumer config: %w", err)
	}
	if err := messaging.ValidateTopic(topic); err != nil {
		return nil, err
	}

	dialer, err := kafka.CreateDialer(&cfg)
	if err != nil {
		return nil, fmt.Errorf("kafka consumer dialer: %w", err)
	}

	if log == nil {
		log = logging.NewDefault("messaging")
	}
	clog := log.WithComponent("kafka.consumer")

	// Rate-limited error logger: log first error, suppress subsequent until recovery.
	var errCount atomic.Int64
	rateLimitedErrLogger := kafkago.LoggerFunc(func(msg string, args ...any) {
		n := errCount.Add(1)
		if n == 1 {
			clog.Warn("Kafka connection issue (retrying automatically)", map[string]any{
				"topic":   topic,
				"groupID": common.ConsumerGroup,
			})
		}
	})

	reader := kafkago.NewReader(kafkago.ReaderConfig{
		Brokers:           cfg.Brokers,
		Topic:             topic,
		GroupID:           common.ConsumerGroup,
		Dialer:            dialer,
		StartOffset:       kafkago.FirstOffset,
		MinBytes:          1,
		MaxBytes:          10e6,
		SessionTimeout:    kafka.ParseDuration(cfg.SessionTimeout),
		HeartbeatInterval: kafka.ParseDuration(cfg.HeartbeatInterval),
		RebalanceTimeout:  kafka.ParseDuration(cfg.RebalanceTimeout),
		ErrorLogger:       rateLimitedErrLogger,
	})

	clog.Debug("Kafka consumer initialized", map[string]any{
		"topic":   topic,
		"groupID": common.ConsumerGroup,
		"brokers": cfg.Brokers,
	})

	return &Consumer{
		reader:         reader,
		topic:          topic,
		groupID:        common.ConsumerGroup,
		log:            clog,
		errCount:       &errCount,
		commitStrategy: common.CommitStrategy,
		clock:          util.SystemClock{},
		closed:         make(chan struct{}),
	}, nil
}

// Consume handles messages one at a time until ctx is canceled, the consumer is closed or a commit fails.
//
// With CommitAfterHandlerSuccess a failed message is handled again, after a delay that doubles from [messaging.DefaultRetryDelay] to [messaging.DefaultMaxRetryDelay], until it succeeds, so no later offset is committed past it; the consumer's partitions wait meanwhile, and [Consumer.ConsumeStatus] reports the failure. A failure wrapping [messaging.ErrTerminal] is logged, committed and skipped; use dead-letter middleware to keep it. With CommitAuto the offset is committed on read, so a failed message is logged and skipped.
func (c *Consumer) Consume(ctx context.Context, handler messaging.MessageHandler) error {
	c.log.DebugCtx(ctx, "Starting consume loop", map[string]any{
		"topic":   c.topic,
		"groupID": c.groupID,
	})

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		msg, err := c.read(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			// kafka-go reports a closed reader as io.EOF.
			if errors.Is(err, io.EOF) {
				return messaging.ErrClosed
			}
			if retryErr := c.handleFailure(ctx, err); retryErr != nil {
				return retryErr
			}
			continue
		}

		c.failures = 0
		if c.errCount.Load() > 0 {
			c.log.InfoCtx(ctx, "Kafka connection recovered", map[string]any{
				"topic":   c.topic,
				"groupID": c.groupID,
			})
			c.errCount.Store(0)
		}

		if err := c.deliver(ctx, handler, msg); err != nil {
			return err
		}
		if c.commitStrategy == messaging.CommitAfterHandlerSuccess {
			if err := c.reader.CommitMessages(ctx, msg); err != nil {
				return fmt.Errorf("kafka commit message: %w", err)
			}
		}
	}
}

// deliver calls handler until msg may be committed; it returns an error only when consumption ends first.
func (c *Consumer) deliver(ctx context.Context, handler messaging.MessageHandler, msg kafkago.Message) error {
	defer c.retrying.Store(nil)
	for attempt := 1; ; attempt++ {
		domainMsg := kafka.FromKafkaMessage(msg)
		err := handler(ctx, domainMsg)
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		retry := c.commitStrategy == messaging.CommitAfterHandlerSuccess && !errors.Is(err, messaging.ErrTerminal)
		c.log.ErrorCtx(ctx, "Message processing failed", map[string]any{
			"error":   err.Error(),
			"topic":   domainMsg.Topic,
			"offset":  domainMsg.Offset,
			"attempt": attempt,
			"retry":   retry,
		})
		if !retry {
			return nil
		}
		c.retrying.Store(&err)
		if err := c.wait(ctx, resilience.CalculateBackoff(attempt, messaging.DefaultRetryDelay, messaging.DefaultMaxRetryDelay)); err != nil {
			return err
		}
	}
}

// ConsumeStatus implements [messaging.ConsumerStatus]: it returns the handler failure of a message being retried.
func (c *Consumer) ConsumeStatus() error {
	if err := c.retrying.Load(); err != nil {
		return *err
	}
	return nil
}

func (c *Consumer) wait(ctx context.Context, d time.Duration) error {
	timer := c.clock.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-c.closed:
		return messaging.ErrClosed
	case <-timer.C():
		return nil
	}
}

func (c *Consumer) read(ctx context.Context) (kafkago.Message, error) {
	if c.commitStrategy == messaging.CommitAfterHandlerSuccess {
		return c.reader.FetchMessage(ctx)
	}
	return c.reader.ReadMessage(ctx)
}

func (c *Consumer) handleFailure(ctx context.Context, err error) error {
	c.failures++
	if c.failures <= 3 {
		c.log.ErrorCtx(ctx, "Kafka read error", map[string]any{
			"error":    err.Error(),
			"failures": c.failures,
			"topic":    c.topic,
			"groupID":  c.groupID,
		})
	}

	backoff := resilience.BackoffDelay(c.failures, resilience.RetryConfig{
		InitialBackoff: time.Second,
		MaxBackoff:     30 * time.Second,
		Strategy:       resilience.LinearBackoff,
		Jitter:         0,
	})

	return c.wait(ctx, backoff)
}

// Topic returns the consumer's topic.
func (c *Consumer) Topic() string { return c.topic }

// GroupID returns the consumer's group ID.
func (c *Consumer) GroupID() string { return c.groupID }

// Stats returns reader statistics.
func (c *Consumer) Stats() kafkago.ReaderStats { return c.reader.Stats() }

// Close shuts down the consumer.
func (c *Consumer) Close() error {
	c.log.Debug("Kafka consumer closing", map[string]any{
		"topic":   c.topic,
		"groupID": c.groupID,
	})
	c.closeOnce.Do(func() { close(c.closed) })
	return c.reader.Close()
}
