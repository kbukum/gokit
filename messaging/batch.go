package messaging

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// ErrBatchPending reports that Send accepted a message but the batch it completed could not be published yet. The batch stays buffered and is retried; do not send the message again.
var ErrBatchPending = errors.New("messaging: batch publish pending")

// BatchConfig configures a BatchProducer.
type BatchConfig struct {
	MaxSize  int           // Max messages per batch (default: 100).
	MaxWait  time.Duration // Max time a message waits before a flush (default: 5s).
	MaxBytes int64         // Max total bytes per batch (0 = unlimited).
	// PublishTimeout bounds a timed flush, which has no caller context (default: 30s).
	PublishTimeout time.Duration
	// OnError receives the failure of a timed flush; the messages stay buffered.
	OnError func(error)
}

func (c *BatchConfig) applyDefaults() {
	if c.MaxSize <= 0 {
		c.MaxSize = 100
	}
	if c.MaxWait <= 0 {
		c.MaxWait = 5 * time.Second
	}
	if c.PublishTimeout <= 0 {
		c.PublishTimeout = 30 * time.Second
	}
}

// BatchProducer buffers messages and flushes them in order via an underlying Producer.
// A message leaves the buffer only after it is published, so the buffer holds at most one batch:
// while a full batch cannot be published, Send rejects new messages.
// It is safe for concurrent use.
type BatchProducer struct {
	producer Producer
	topic    string
	cfg      BatchConfig

	// publishing serializes flushes, which keeps messages in order.
	publishing sync.Mutex

	mu     sync.Mutex
	buf    []Message
	bytes  int64
	timer  *time.Timer
	closed bool
}

// NewBatchProducer creates a BatchProducer that publishes to topic via p.
func NewBatchProducer(p Producer, topic string, cfg BatchConfig) *BatchProducer {
	cfg.applyDefaults()
	return &BatchProducer{producer: p, topic: topic, cfg: cfg}
}

// Send buffers a message and flushes when MaxSize or MaxBytes is reached. An error other than
// [ErrBatchPending] means the message was not accepted.
func (b *BatchProducer) Send(ctx context.Context, msg Message) error {
	for {
		b.mu.Lock()
		if b.closed {
			b.mu.Unlock()
			return ErrClosed
		}
		if !b.fullLocked() {
			break
		}
		b.mu.Unlock()
		if err := b.Flush(ctx); err != nil {
			return err
		}
	}
	msg.Topic = b.topic
	b.buf = append(b.buf, msg)
	b.bytes += int64(len(msg.Payload))
	b.armLocked()
	full := b.fullLocked()
	b.mu.Unlock()

	if full {
		if err := b.Flush(ctx); err != nil {
			return fmt.Errorf("%w: %w", ErrBatchPending, err)
		}
	}
	return nil
}

// Flush publishes all buffered messages. Messages that fail stay buffered.
func (b *BatchProducer) Flush(ctx context.Context) error {
	b.publishing.Lock()
	defer b.publishing.Unlock()
	for {
		b.mu.Lock()
		if len(b.buf) == 0 {
			b.stopLocked()
			b.mu.Unlock()
			return nil
		}
		msg := b.buf[0]
		b.mu.Unlock()

		if err := b.producer.Send(ctx, msg); err != nil {
			return err
		}

		b.mu.Lock()
		b.buf = b.buf[1:]
		b.bytes -= int64(len(msg.Payload))
		b.mu.Unlock()
	}
}

// Close stops the timer and flushes the remaining messages. If the flush fails, call Close again to retry.
func (b *BatchProducer) Close(ctx context.Context) error {
	b.mu.Lock()
	b.closed = true
	b.stopLocked()
	b.mu.Unlock()
	return b.Flush(ctx)
}

func (b *BatchProducer) fullLocked() bool {
	return len(b.buf) >= b.cfg.MaxSize || (b.cfg.MaxBytes > 0 && b.bytes >= b.cfg.MaxBytes)
}

func (b *BatchProducer) armLocked() {
	if b.timer == nil {
		b.timer = time.AfterFunc(b.cfg.MaxWait, b.timerFlush)
	}
}

func (b *BatchProducer) stopLocked() {
	if b.timer != nil {
		b.timer.Stop()
		b.timer = nil
	}
}

func (b *BatchProducer) timerFlush() {
	b.mu.Lock()
	b.timer = nil
	b.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), b.cfg.PublishTimeout)
	defer cancel()
	err := b.Flush(ctx)
	if err == nil {
		return
	}
	b.mu.Lock()
	if !b.closed {
		b.armLocked()
	}
	b.mu.Unlock()
	if b.cfg.OnError != nil {
		b.cfg.OnError(err)
	}
}
