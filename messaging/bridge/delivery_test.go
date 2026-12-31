package bridge_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/kbukum/gokit/messaging"
	"github.com/kbukum/gokit/messaging/bridge"
)

type scriptedConsumer struct {
	messaging.Consumer
	fail  error
	acked chan string
}

func (c *scriptedConsumer) Consume(ctx context.Context, handle messaging.MessageHandler) error {
	msg := messaging.Message{Payload: []byte("a")}
	if err := handle(ctx, msg); err != nil {
		return err
	}
	c.acked <- string(msg.Payload)
	return c.fail
}

func TestConsumerStreamAcknowledgesOnNextAndReportsFailures(t *testing.T) {
	t.Parallel()
	broken := errors.New("connection lost")
	consumer := &scriptedConsumer{fail: broken, acked: make(chan string, 1)}
	iter, err := bridge.ConsumerAsStream("s", consumer).Execute(context.Background(), struct{}{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = iter.Close() }()
	ctx := context.Background()
	if _, ok, err := iter.Next(ctx); !ok || err != nil {
		t.Fatal(ok, err)
	}
	select {
	case got := <-consumer.acked:
		t.Fatalf("%q acknowledged before it was processed", got)
	case <-time.After(20 * time.Millisecond):
	}
	if _, ok, err := iter.Next(ctx); ok || !errors.Is(err, broken) {
		t.Fatalf("Next = %t, %v; want the consume error", ok, err)
	}
	if got := <-consumer.acked; got != "a" {
		t.Fatalf("acked %q", got)
	}
}
