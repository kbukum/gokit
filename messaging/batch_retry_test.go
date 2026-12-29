package messaging

import (
	"context"
	"errors"
	"testing"
	"time"
)

// flakyProducer fails its first n sends.
type flakyProducer struct {
	stubProducer
	failures int
}

func (p *flakyProducer) Send(ctx context.Context, msg Message) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.failures > 0 {
		p.failures--
		return errors.New("broker unavailable")
	}
	p.messages = append(p.messages, msg)
	return nil
}

func (p *flakyProducer) delivered() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	var s string
	for _, m := range p.messages {
		s += string(m.Payload) + m.Headers["trace"]
	}
	return s
}

func TestBatchProducerKeepsFailedBatchesAndAppliesBackpressure(t *testing.T) {
	t.Parallel()
	producer := &flakyProducer{failures: 2}
	batch := NewBatchProducer(producer, "topic", BatchConfig{MaxSize: 2, MaxWait: time.Hour})
	ctx := context.Background()
	msg := func(v string) Message {
		return Message{Payload: []byte(v), Headers: map[string]string{"trace": v}}
	}
	if err := batch.Send(ctx, msg("a")); err != nil {
		t.Fatal(err)
	}
	if err := batch.Send(ctx, msg("b")); !errors.Is(err, ErrBatchPending) {
		t.Fatalf("triggered flush failure = %v, want ErrBatchPending", err)
	}
	if err := batch.Send(ctx, msg("x")); err == nil || errors.Is(err, ErrBatchPending) {
		t.Fatalf("a full batch must reject new messages, got %v", err)
	}
	if err := batch.Send(ctx, msg("c")); err != nil {
		t.Fatal(err)
	}
	if err := batch.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if got := producer.delivered(); got != "aabbcc" {
		t.Fatalf("delivered %q, want every accepted message once, in order, with headers", got)
	}
}

func TestBatchProducerTimerRearmsAndRetries(t *testing.T) {
	t.Parallel()
	producer := &flakyProducer{failures: 1}
	errs := make(chan error, 1)
	batch := NewBatchProducer(producer, "topic", BatchConfig{MaxSize: 10, MaxWait: 10 * time.Millisecond, OnError: func(err error) { errs <- err }})
	defer func() { _ = batch.Close(context.Background()) }()
	want := ""
	for _, v := range []string{"a", "b"} {
		if err := batch.Send(context.Background(), Message{Payload: []byte(v)}); err != nil {
			t.Fatal(err)
		}
		want += v
		deadline := time.After(5 * time.Second)
		for producer.delivered() != want {
			select {
			case <-deadline:
				t.Fatalf("delivered %q, want %q", producer.delivered(), want)
			case <-time.After(time.Millisecond):
			}
		}
	}
	if len(errs) != 1 {
		t.Fatal("the failed timed flush was not reported")
	}
}
