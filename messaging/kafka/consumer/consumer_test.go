package consumer

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	kafkago "github.com/segmentio/kafka-go"

	"github.com/kbukum/gokit/logging"
	"github.com/kbukum/gokit/messaging"
	"github.com/kbukum/gokit/messaging/kafka"
	"github.com/kbukum/gokit/util"
)

type fakeKafkaReader struct {
	fetch     chan kafkago.Message
	readErr   error
	commitErr error
	// failCommits limits commitErr to that many commits; zero fails every commit.
	failCommits int
	committed   int
	offsets     []int64
	closed      bool
}

func (r *fakeKafkaReader) next(ctx context.Context) (kafkago.Message, error) {
	if r.readErr != nil {
		return kafkago.Message{}, r.readErr
	}
	select {
	case <-ctx.Done():
		return kafkago.Message{}, ctx.Err()
	case msg, ok := <-r.fetch:
		if !ok {
			<-ctx.Done()
			return kafkago.Message{}, ctx.Err()
		}
		return msg, nil
	}
}

func (r *fakeKafkaReader) ReadMessage(ctx context.Context) (kafkago.Message, error) {
	return r.next(ctx)
}

func (r *fakeKafkaReader) FetchMessage(ctx context.Context) (kafkago.Message, error) {
	return r.next(ctx)
}

func (r *fakeKafkaReader) CommitMessages(_ context.Context, msgs ...kafkago.Message) error {
	if r.commitErr != nil {
		err := r.commitErr
		if r.failCommits > 0 {
			r.failCommits--
			if r.failCommits == 0 {
				r.commitErr = nil
			}
		}
		return err
	}
	r.committed += len(msgs)
	for i := range msgs {
		r.offsets = append(r.offsets, msgs[i].Offset)
	}
	return nil
}

func (r *fakeKafkaReader) Stats() kafkago.ReaderStats { return kafkago.ReaderStats{} }

func (r *fakeKafkaReader) Close() error { r.closed = true; return nil }

func newTestConsumer(r kafkaReader, strategy messaging.CommitStrategy) *Consumer {
	var errCount atomic.Int64
	return &Consumer{
		reader:         r,
		topic:          "orders",
		log:            logging.MustNew(&logging.Config{Level: "error"}, "test").WithComponent("kafka.consumer"),
		errCount:       &errCount,
		commitStrategy: strategy,
		clock:          util.SystemClock{},
		closed:         make(chan struct{}),
	}
}

func TestConsumerDeliversMessageAndLogsRecovery(t *testing.T) {
	fetch := make(chan kafkago.Message, 1)
	fetch <- kafkago.Message{Topic: "orders", Value: []byte("payload"), Offset: 3}
	r := &fakeKafkaReader{fetch: fetch}
	c := newTestConsumer(r, messaging.CommitAuto)
	c.errCount.Store(2) // simulate a prior connection blip to exercise the recovery branch

	ctx, cancel := context.WithCancel(context.Background())
	var got messaging.Message
	err := c.Consume(ctx, func(_ context.Context, msg messaging.Message) error {
		got = msg
		cancel()
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Consume = %v, want context.Canceled", err)
	}
	if string(got.Payload) != "payload" {
		t.Fatalf("delivered value = %q", got.Payload)
	}
	if c.errCount.Load() != 0 {
		t.Fatalf("errCount = %d, want reset to 0 after recovery", c.errCount.Load())
	}
}

func TestConsumerCommitsAfterHandlerSuccess(t *testing.T) {
	fetch := make(chan kafkago.Message, 1)
	fetch <- kafkago.Message{Topic: "orders", Value: []byte("x"), Offset: 7}
	r := &fakeKafkaReader{fetch: fetch}
	c := newTestConsumer(r, messaging.CommitAfterHandlerSuccess)

	ctx, cancel := context.WithCancel(context.Background())
	err := c.Consume(ctx, func(_ context.Context, _ messaging.Message) error {
		cancel()
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Consume = %v, want context.Canceled", err)
	}
	if r.committed != 1 {
		t.Fatalf("committed = %d, want commit after successful handler", r.committed)
	}
}

func TestConsumerSurfacesCommitFailure(t *testing.T) {
	fetch := make(chan kafkago.Message, 1)
	fetch <- kafkago.Message{Topic: "orders", Value: []byte("x")}
	commitErr := errors.New("commit rejected during rebalance")
	r := &fakeKafkaReader{fetch: fetch, commitErr: commitErr}
	c := newTestConsumer(r, messaging.CommitAfterHandlerSuccess)

	err := c.Consume(context.Background(), func(context.Context, messaging.Message) error { return nil })
	if !errors.Is(err, commitErr) {
		t.Fatalf("Consume = %v, want commit failure surfaced (not silently dropped)", err)
	}
}

// instantClock fires every timer at once and records the requested delays.
type instantClock struct {
	util.SystemClock
	delays []time.Duration
}

func (c *instantClock) NewTimer(d time.Duration) util.Timer {
	c.delays = append(c.delays, d)
	return c.SystemClock.NewTimer(0)
}

func twoMessages() chan kafkago.Message {
	fetch := make(chan kafkago.Message, 2)
	fetch <- kafkago.Message{Topic: "orders", Value: []byte("a"), Offset: 1}
	fetch <- kafkago.Message{Topic: "orders", Value: []byte("b"), Offset: 2}
	return fetch
}

func TestConsumerRetriesFailedMessageBeforeMovingOn(t *testing.T) {
	r := &fakeKafkaReader{fetch: twoMessages()}
	c := newTestConsumer(r, messaging.CommitAfterHandlerSuccess)
	clock := &instantClock{}
	c.clock = clock

	ctx, cancel := context.WithCancel(context.Background())
	var handled []int64
	var status []error
	err := c.Consume(ctx, func(_ context.Context, msg messaging.Message) error {
		handled = append(handled, msg.Offset)
		status = append(status, c.ConsumeStatus())
		switch {
		case len(handled) < 3:
			return errors.New("dependency down")
		case msg.Offset == 2:
			cancel()
		}
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Consume = %v, want context.Canceled", err)
	}
	if !slices.Equal(handled, []int64{1, 1, 1, 2}) {
		t.Fatalf("handled offsets = %v, want the failed message retried in place", handled)
	}
	if !slices.Equal(r.offsets, []int64{1, 2}) {
		t.Fatalf("committed offsets = %v, want each committed after success", r.offsets)
	}
	if !slices.Equal(clock.delays, []time.Duration{time.Second, 2 * time.Second}) {
		t.Fatalf("retry delays = %v, want doubling backoff", clock.delays)
	}
	if status[1] == nil || status[3] != nil {
		t.Fatalf("consume status = %v, want a failure only while retrying", status)
	}
}

func TestConsumerSkipsTerminalFailures(t *testing.T) {
	r := &fakeKafkaReader{fetch: twoMessages()}
	c := newTestConsumer(r, messaging.CommitAfterHandlerSuccess)

	ctx, cancel := context.WithCancel(context.Background())
	err := c.Consume(ctx, func(_ context.Context, msg messaging.Message) error {
		if msg.Offset == 1 {
			return fmt.Errorf("undecodable: %w", messaging.ErrTerminal)
		}
		cancel()
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Consume = %v, want context.Canceled", err)
	}
	if !slices.Equal(r.offsets, []int64{1, 2}) {
		t.Fatalf("committed offsets = %v, want the terminal failure committed", r.offsets)
	}
}

func TestConsumerAutoCommitContinuesAfterFailure(t *testing.T) {
	r := &fakeKafkaReader{fetch: twoMessages()}
	c := newTestConsumer(r, messaging.CommitAuto)

	ctx, cancel := context.WithCancel(context.Background())
	var handled []int64
	err := c.Consume(ctx, func(_ context.Context, msg messaging.Message) error {
		handled = append(handled, msg.Offset)
		if msg.Offset == 2 {
			cancel()
		}
		return errors.New("handler failed")
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Consume = %v, want context.Canceled", err)
	}
	if !slices.Equal(handled, []int64{1, 2}) {
		t.Fatalf("handled offsets = %v, want consumption to continue", handled)
	}
}

func TestConsumerCloseEndsRetryWithoutCommit(t *testing.T) {
	r := &fakeKafkaReader{fetch: twoMessages()}
	c := newTestConsumer(r, messaging.CommitAfterHandlerSuccess)

	err := c.Consume(context.Background(), func(context.Context, messaging.Message) error {
		if err := c.Close(); err != nil {
			t.Error(err)
		}
		return errors.New("handler failed")
	})
	if !errors.Is(err, messaging.ErrClosed) {
		t.Fatalf("Consume = %v, want messaging.ErrClosed", err)
	}
	if len(r.offsets) != 0 {
		t.Fatalf("committed offsets = %v, want none", r.offsets)
	}
}

func TestConsumerClosedReaderEndsConsume(t *testing.T) {
	c := newTestConsumer(&fakeKafkaReader{readErr: io.EOF}, messaging.CommitAuto)

	err := c.Consume(context.Background(), func(context.Context, messaging.Message) error { return nil })
	if !errors.Is(err, messaging.ErrClosed) {
		t.Fatalf("Consume = %v, want messaging.ErrClosed", err)
	}
}

func TestManagedConsumerRestartsAfterCommitFailure(t *testing.T) {
	r := &fakeKafkaReader{fetch: twoMessages(), commitErr: errors.New("rebalance in progress"), failCommits: 1}
	handled := make(chan int64, 2)
	mc, err := newManagedConsumer(newTestConsumer(r, messaging.CommitAfterHandlerSuccess), ManagedConsumerConfig{
		Common: messaging.Config{ConsumerGroup: "workers"},
		Handler: func(_ context.Context, msg messaging.Message) error {
			handled <- msg.Offset
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := mc.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = mc.Stop(context.Background()) })
	for _, want := range []int64{1, 2} {
		select {
		case got := <-handled:
			if got != want {
				t.Fatalf("handled offset %d, want %d", got, want)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("consumer did not restart after a commit failure")
		}
	}
}

func TestConsumerReadErrorBacksOffThenHonorsCancellation(t *testing.T) {
	r := &fakeKafkaReader{readErr: errors.New("transient read error")}
	c := newTestConsumer(r, messaging.CommitAuto)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	err := c.Consume(ctx, func(context.Context, messaging.Message) error { return nil })
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Consume = %v, want DeadlineExceeded during backoff", err)
	}
	if c.failures == 0 {
		t.Fatal("expected read error to increment the failure counter (backoff path)")
	}
}

func TestConsumerCloseClosesReader(t *testing.T) {
	r := &fakeKafkaReader{}
	c := newTestConsumer(r, messaging.CommitAuto)

	if err := c.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if !r.closed {
		t.Fatal("Close must close the underlying reader")
	}
}

func TestConsumerStatsDelegatesToReader(t *testing.T) {
	c := newTestConsumer(&fakeKafkaReader{}, messaging.CommitAuto)
	if got := c.Stats(); got.Topic != "" {
		t.Fatalf("Stats = %#v, want zero-value from fake reader", got)
	}
}

func TestNewManagedConsumerExposesGroupID(t *testing.T) {
	mc, err := NewManagedConsumer(ManagedConsumerConfig{
		Common:  messaging.Config{Adapter: "kafka", ConsumerGroup: "workers"},
		Config:  kafka.Config{Brokers: []string{"127.0.0.1:1"}},
		Topic:   "events",
		Handler: func(context.Context, messaging.Message) error { return nil },
		Log:     logging.MustNew(&logging.Config{Level: "error"}, "test"),
	})
	if err != nil {
		t.Fatalf("NewManagedConsumer: %v", err)
	}
	if mc.GroupID() != "workers" {
		t.Fatalf("GroupID = %q, want workers", mc.GroupID())
	}
}
