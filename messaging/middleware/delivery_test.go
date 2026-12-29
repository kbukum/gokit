package middleware

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/kbukum/gokit/messaging"
)

func TestDedupRedeliversFailedMessages(t *testing.T) {
	t.Parallel()
	calls, fail := 0, true
	var handler messaging.MessageHandler
	msg := messaging.Message{Headers: map[string]string{"message-id": "1"}}
	handler = DedupHandler(func(ctx context.Context, m messaging.Message) error {
		calls++
		if !fail {
			return nil
		}
		if err := handler(ctx, m); !errors.Is(err, ErrDuplicateInFlight) {
			t.Errorf("concurrent duplicate = %v, want ErrDuplicateInFlight", err)
		}
		return errors.New("try again")
	}, DedupConfig{})
	if err := handler(context.Background(), msg); err == nil {
		t.Fatal("want handler error")
	}
	fail = false
	for range 2 {
		if err := handler(context.Background(), msg); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 2 {
		t.Fatalf("handler calls = %d, want 2: the failed delivery retried, the success deduplicated", calls)
	}
}

func TestDeadLetterIsReplayable(t *testing.T) {
	t.Parallel()
	pub := &mockPublisher{}
	original := messaging.Message{Topic: "orders", Key: "k", Payload: []byte(`{"token":"abc"}`), Headers: map[string]string{"content-type": "application/json"}}
	if err := NewDeadLetterProducer(pub).Send(context.Background(), original, errors.New("password=hunter2")); err != nil {
		t.Fatal(err)
	}
	got := pub.last
	if got.Topic != "orders.dlq" || got.Key != "k" || !bytes.Equal(got.Payload, original.Payload) || got.Headers["content-type"] != "application/json" {
		t.Fatalf("dead letter lost the original message: %+v", got)
	}
	if got.Headers[HeaderDLQOriginalTopic] != "orders" || got.Headers[HeaderDLQError] != redactedValue {
		t.Fatalf("dead letter metadata = %v", got.Headers)
	}
	if _, ok := original.Headers[HeaderDLQError]; ok {
		t.Fatal("the original headers were mutated")
	}
}

func TestRetryDoesNotDeadLetterDuringShutdown(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	exhausted := false
	handler := RetryHandler(func(context.Context, messaging.Message) error {
		cancel()
		return errors.New("interrupted")
	}, RetryMiddlewareConfig{OnExhausted: func(context.Context, messaging.Message, error) error {
		exhausted = true
		return nil
	}})
	if err := handler(ctx, messaging.Message{}); err == nil || exhausted {
		t.Fatalf("err = %v exhausted = %t; a canceled message must be redelivered", err, exhausted)
	}
}
