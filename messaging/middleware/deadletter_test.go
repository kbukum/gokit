package middleware

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/kbukum/gokit/messaging"
)

// mockPublisher records the last message sent.
type mockPublisher struct {
	messaging.Producer
	last messaging.Message
	err  error
}

func (m *mockPublisher) Send(_ context.Context, msg messaging.Message) error {
	m.last = msg
	return m.err
}

func TestDeadLetterProducerTopicAndErrors(t *testing.T) {
	pub := &mockPublisher{}
	d := NewDeadLetterProducer(pub, WithSuffix("-dead-letter"))
	if err := d.Send(context.Background(), messaging.Message{Topic: "payments"}, errors.New("err")); err != nil {
		t.Fatal(err)
	}
	if pub.last.Topic != "payments-dead-letter" || pub.last.Key != "" || pub.last.Headers[HeaderDLQTimestamp] == "" {
		t.Fatalf("dead letter = %+v", pub.last)
	}
	pubErr := errors.New("publish failed")
	pub.err = pubErr
	if err := d.Send(context.Background(), messaging.Message{Topic: "t"}, errors.New("original")); !errors.Is(err, pubErr) {
		t.Fatalf("error = %v, want publisher error", err)
	}
}

func TestDeadLetterErrorSummaryIsBounded(t *testing.T) {
	pub := &mockPublisher{}
	d := NewDeadLetterProducer(pub)
	if err := d.Send(context.Background(), messaging.Message{Topic: "t"}, errors.New(strings.Repeat("é", maxDLQErrorBytes))); err != nil {
		t.Fatal(err)
	}
	summary, ok := strings.CutSuffix(pub.last.Headers[HeaderDLQError], "…")
	if !ok || len(summary) > maxDLQErrorBytes {
		t.Fatalf("summary of %d bytes, truncated=%t", len(summary), ok)
	}
}
