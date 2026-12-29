package rabbitmq

import (
	"context"
	"errors"
	"testing"

	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/kbukum/gokit/messaging"
)

func TestDefaultExchangeRoutesToTheTopicQueue(t *testing.T) {
	ch := &fakeRabbitChannel{}
	p := &Producer{cfg: Config{QueuePrefix: "app", RoutingKeyPrefix: "rk", QueueName: "shared", PublishTimeout: "1s"}, ch: ch, retryAttempts: 1, declared: map[string]struct{}{}}
	if err := p.PublishBinary(context.Background(), "orders", "", nil); err != nil {
		t.Fatal(err)
	}
	if len(ch.declaredQueues) != 1 || ch.declaredQueues[0] != "app.orders" || ch.published[0].key != "app.orders" {
		t.Fatalf("declared %v, routed to %q: want the topic queue for both", ch.declaredQueues, ch.published[0].key)
	}
	if _, err := NewConsumer(Config{AllowInsecureDev: true, URL: "amqp://h/", QueueName: "shared"}, "orders"); err == nil {
		t.Fatal("a queue that publishers cannot route to must be refused")
	}
}

func TestProducerReplacesAFailedChannel(t *testing.T) {
	broken := &fakeRabbitChannel{publishErr: errors.New("channel closed by broker")}
	healthy := &fakeRabbitChannel{}
	channels := []rabbitChannel{broken, healthy}
	p := &Producer{
		cfg: Config{PublishTimeout: "1s"}, retryAttempts: 1, declared: map[string]struct{}{},
		dial: func(Config) (rabbitConn, error) {
			ch := channels[0]
			channels = channels[1:]
			return &fakeRabbitConn{ch: ch}, nil
		},
	}
	if err := p.PublishBinary(context.Background(), "orders", "", []byte("x")); err == nil {
		t.Fatal("want publish error")
	}
	if err := p.PublishBinary(context.Background(), "orders", "", []byte("x")); err != nil {
		t.Fatalf("publish after channel failure: %v", err)
	}
	if !broken.closed || len(healthy.published) != 1 || len(healthy.declaredQueues) != 1 {
		t.Fatalf("broken closed=%t healthy published=%d declared=%v", broken.closed, len(healthy.published), healthy.declaredQueues)
	}
}

func TestConsumerSetupFailuresKeepTheCauseAndReleaseResources(t *testing.T) {
	cause := errors.New("broker refused")
	for _, step := range []string{"channel", "exchange", "queue", "bind", "qos", "consume"} {
		t.Run(step, func(t *testing.T) {
			ch := &fakeRabbitChannel{}
			conn := &fakeRabbitConn{ch: ch}
			switch step {
			case "channel":
				conn.channelErr = cause
			case "exchange":
				ch.exchangeErr = cause
			case "queue":
				ch.queueErr = cause
			case "bind":
				ch.bindErr = cause
			case "qos":
				ch.qosErr = cause
			case "consume":
				ch.consumeErr = cause
			}
			c := &Consumer{
				cfg:   Config{Exchange: "ex", ExchangeType: "topic", PrefetchCount: 1},
				dial:  func(Config) (rabbitConn, error) { return conn, nil },
				topic: "orders", queue: "orders",
			}
			err := c.Consume(context.Background(), func(context.Context, messaging.Message) error { return nil })
			if !errors.Is(err, cause) {
				t.Fatalf("Consume = %v, want the broker cause", err)
			}
			if !conn.closed || (step != "channel" && !ch.closed) {
				t.Fatalf("closed conn=%t channel=%t", conn.closed, ch.closed)
			}
		})
	}
}

func TestConfigValidateRejectsUnusableSettings(t *testing.T) {
	for name, change := range map[string]func(*Config){
		"missing host":      func(c *Config) { c.URL = "amqps://" },
		"other scheme":      func(c *Config) { c.URL = "https://localhost" },
		"negative prefetch": func(c *Config) { c.PrefetchCount = -1 },
		"queue name":        func(c *Config) { c.QueueName = "bad queue!" },
		"bad duration":      func(c *Config) { c.RequeueDelay = "soon" },
		"zero duration":     func(c *Config) { c.PublishTimeout = "0s" },
	} {
		cfg := Config{URL: "amqps://localhost:5671/"}
		cfg.ApplyDefaults()
		if err := cfg.Validate(); err != nil {
			t.Fatalf("baseline config: %v", err)
		}
		change(&cfg)
		if cfg.Validate() == nil {
			t.Errorf("%s: want a validation error", name)
		}
	}
}

type nackRecorder struct {
	fakeAcknowledger
	requeued []bool
}

func (a *nackRecorder) Nack(_ uint64, _, requeue bool) error {
	a.requeued = append(a.requeued, requeue)
	return nil
}

func TestConsumerRequeuesFailuresAndKeepsConsuming(t *testing.T) {
	acks := &nackRecorder{}
	deliveries := make(chan amqp.Delivery, 3)
	for tag, body := range []string{"retry", "poison", "ok"} {
		deliveries <- amqp.Delivery{Acknowledger: acks, DeliveryTag: uint64(tag + 1), Body: []byte(body), Redelivered: body == "retry"}
	}
	c := &Consumer{ch: &fakeRabbitChannel{deliveries: deliveries}, cfg: Config{RequeueDelay: "1ms"}, topic: "orders", queue: "orders"}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	err := c.Consume(ctx, func(_ context.Context, msg messaging.Message) error {
		switch string(msg.Payload) {
		case "retry":
			return errors.New("temporary")
		case "poison":
			return errors.Join(errors.New("bad payload"), messaging.ErrTerminal)
		}
		cancel()
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Consume = %v, want to keep consuming until canceled", err)
	}
	if acks.acked != 1 || len(acks.requeued) != 2 || !acks.requeued[0] || acks.requeued[1] {
		t.Fatalf("acked=%d requeue=%v", acks.acked, acks.requeued)
	}
}
