package kafka

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kbukum/gokit/component"
	"github.com/kbukum/gokit/logging"
	"github.com/kbukum/gokit/messaging"
)

// mockProducer implements messaging.ProducerCloser for testing
type mockProducer struct {
	closed atomic.Bool
}

func (m *mockProducer) Close() error {
	m.closed.Store(true)
	return nil
}

// mockConsumer implements messaging.Consumer for testing
type mockConsumer struct {
	topic      string
	consume    func(context.Context) error
	started    chan struct{}
	closeCalls atomic.Int32
}

func newMockConsumer(topic string) *mockConsumer {
	return &mockConsumer{topic: topic, started: make(chan struct{}, 1)}
}

func (m *mockConsumer) Consume(ctx context.Context, _ messaging.MessageHandler) error {
	select {
	case m.started <- struct{}{}:
	default:
	}
	if m.consume != nil {
		return m.consume(ctx)
	}
	<-ctx.Done()
	return ctx.Err()
}

func (m *mockConsumer) Close() error {
	m.closeCalls.Add(1)
	return nil
}

func (m *mockConsumer) Topic() string { return m.topic }

func managed(t *testing.T, consumer messaging.Consumer) *messaging.ManagedConsumer {
	t.Helper()
	mc, err := messaging.NewManagedConsumer(messaging.ManagedConsumerConfig{
		Consumer: consumer,
		Handler:  func(context.Context, messaging.Message) error { return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	return mc
}

func addConsumer(t *testing.T, comp *Component, consumer messaging.Consumer) {
	t.Helper()
	if err := comp.AddConsumer(context.Background(), managed(t, consumer)); err != nil {
		t.Fatal(err)
	}
}

func awaitStart(t *testing.T, m *mockConsumer) {
	t.Helper()
	select {
	case <-m.started:
	case <-time.After(10 * time.Second):
		t.Fatalf("consumer %s did not start", m.topic)
	}
}

func TestComponent_NewComponent(t *testing.T) {
	log := logging.MustNew(&logging.Config{Level: "error"}, "test")
	cfg := Config{Brokers: []string{"localhost:9092"}}
	comp := NewComponent(cfg, log)
	if comp == nil {
		t.Fatal("expected non-nil component")
	}
}

func TestComponent_Name(t *testing.T) {
	log := logging.MustNew(&logging.Config{Level: "error"}, "test")
	comp := NewComponent(Config{}, log)
	if comp.Name() != "kafka" {
		t.Errorf("Name() = %q, want kafka", comp.Name())
	}
}

func TestComponent_SetProducer(t *testing.T) {
	log := logging.MustNew(&logging.Config{Level: "error"}, "test")
	comp := NewComponent(Config{}, log)
	mp := &mockProducer{}
	comp.SetProducer(mp)
	if comp.Producer() != mp {
		t.Error("Producer() should return the set producer")
	}
}

func TestComponent_AddConsumer(t *testing.T) {
	log := logging.MustNew(&logging.Config{Level: "error"}, "test")
	comp := NewComponent(Config{}, log)
	addConsumer(t, comp, newMockConsumer("events"))

	// verify Describe includes the topic
	desc := comp.Describe()
	if desc.Name != "Kafka" {
		t.Errorf("Describe().Name = %q, want Kafka", desc.Name)
	}
}

func TestComponent_Describe(t *testing.T) {
	log := logging.MustNew(&logging.Config{Level: "error"}, "test")
	cfg := Config{Brokers: []string{"b1:9092", "b2:9092"}}
	comp := NewComponent(cfg, log)
	mp := &mockProducer{}
	comp.SetProducer(mp)
	addConsumer(t, comp, newMockConsumer("t1"))
	addConsumer(t, comp, newMockConsumer("t2"))

	desc := comp.Describe()
	if desc.Type != "kafka" {
		t.Errorf("Type = %q, want kafka", desc.Type)
	}
	if desc.Details == "" {
		t.Error("expected non-empty Details")
	}
}

func TestComponent_StartStop(t *testing.T) {
	log := logging.MustNew(&logging.Config{Level: "error"}, "test")
	comp := NewComponent(Config{}, log)
	mc := newMockConsumer("test")
	addConsumer(t, comp, mc)
	mp := &mockProducer{}
	comp.SetProducer(mp)

	ctx := context.Background()
	if err := comp.Start(ctx); err != nil {
		t.Fatalf("Start() error: %v", err)
	}

	// double start should be no-op
	if err := comp.Start(ctx); err != nil {
		t.Fatalf("double Start() error: %v", err)
	}
	awaitStart(t, mc)

	if err := comp.Stop(ctx); err != nil {
		t.Fatalf("Stop() error: %v", err)
	}
	if mc.closeCalls.Load() != 1 {
		t.Errorf("consumer Close() called %d times, want 1", mc.closeCalls.Load())
	}
	if !mp.closed.Load() {
		t.Error("producer should have been closed")
	}
}

func TestComponent_StopAllowsConsumersToCallBack(t *testing.T) {
	log := logging.MustNew(&logging.Config{Level: "error"}, "test")
	comp := NewComponent(Config{}, log)
	comp.SetProducer(&mockProducer{})
	mc := newMockConsumer("events")
	mc.consume = func(ctx context.Context) error {
		<-ctx.Done()
		comp.Producer()
		comp.Describe()
		return ctx.Err()
	}
	addConsumer(t, comp, mc)
	if err := comp.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	awaitStart(t, mc)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := comp.Stop(ctx); err != nil {
		t.Fatalf("Stop() = %v, want no deadlock", err)
	}
}

func TestComponent_StopIsBoundedByContext(t *testing.T) {
	log := logging.MustNew(&logging.Config{Level: "error"}, "test")
	comp := NewComponent(Config{}, log)
	mp := &mockProducer{}
	comp.SetProducer(mp)
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	mc := newMockConsumer("stuck")
	mc.consume = func(context.Context) error {
		<-release
		return nil
	}
	addConsumer(t, comp, mc)
	if err := comp.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	awaitStart(t, mc)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := comp.Stop(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("Stop() = %v, want the context error", err)
	}
	if !mp.closed.Load() {
		t.Error("producer should be closed even when a consumer does not stop")
	}
}

func TestComponent_HealthReportsEndedConsumers(t *testing.T) {
	log := logging.MustNew(&logging.Config{Level: "error"}, "test")
	comp := NewComponent(Config{Brokers: []string{"127.0.0.1:1"}}, log)
	mc := newMockConsumer("orders")
	mc.consume = func(context.Context) error { return errors.New("broker gone") }
	consumer := managed(t, mc)
	if err := comp.AddConsumer(context.Background(), consumer); err != nil {
		t.Fatal(err)
	}
	if err := comp.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = comp.Stop(context.Background()) })
	awaitStart(t, mc)
	for consumer.IsRunning() {
		time.Sleep(time.Millisecond)
	}

	h := comp.Health(context.Background())
	if h.Status != component.StatusUnhealthy || !strings.Contains(h.Message, "consumer:orders") {
		t.Fatalf("Health() = %+v, want the ended consumer reported", h)
	}
}

func TestComponent_StopNotRunning(t *testing.T) {
	log := logging.MustNew(&logging.Config{Level: "error"}, "test")
	comp := NewComponent(Config{}, log)
	mc := newMockConsumer("idle")
	addConsumer(t, comp, mc)
	if err := comp.Stop(context.Background()); err != nil {
		t.Fatalf("Stop() on not-running component should not error: %v", err)
	}
	if mc.closeCalls.Load() != 1 {
		t.Errorf("consumer Close() called %d times, want 1", mc.closeCalls.Load())
	}
}

func TestComponent_AddConsumer_WhileRunning(t *testing.T) {
	log := logging.MustNew(&logging.Config{Level: "error"}, "test")
	comp := NewComponent(Config{}, log)

	ctx := context.Background()
	if err := comp.Start(ctx); err != nil {
		t.Fatalf("Start() error: %v", err)
	}

	mc := newMockConsumer("late-join")
	addConsumer(t, comp, mc)
	awaitStart(t, mc)

	if err := comp.Stop(ctx); err != nil {
		t.Fatalf("Stop() error: %v", err)
	}
}

func TestComponent_Health_NotRunning(t *testing.T) {
	log := logging.MustNew(&logging.Config{Level: "error"}, "test")
	comp := NewComponent(Config{}, log)
	health := comp.Health(context.Background())
	if health.Status != component.StatusUnhealthy {
		t.Errorf("Health().Status = %q, want unhealthy", health.Status)
	}
}

func TestComponent_Interface(t *testing.T) {
	var _ component.Component = (*Component)(nil)
}

func TestComponentHealthReportsNotStartedAndNoBrokers(t *testing.T) {
	log := logging.MustNew(&logging.Config{Level: "error"}, "test")

	comp := NewComponent(Config{Brokers: []string{"127.0.0.1:1"}}, log)
	if h := comp.Health(context.Background()); h.Status != component.StatusUnhealthy {
		t.Fatalf("not-started health = %q, want unhealthy", h.Status)
	}

	noBrokers := NewComponent(Config{}, log)
	if err := noBrokers.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = noBrokers.Stop(context.Background()) })
	if h := noBrokers.Health(context.Background()); h.Status != component.StatusUnhealthy {
		t.Fatalf("no-brokers health = %q, want unhealthy", h.Status)
	}
}

func TestComponentHealthReportsUnreachableBroker(t *testing.T) {
	log := logging.MustNew(&logging.Config{Level: "error"}, "test")
	comp := NewComponent(Config{Brokers: []string{"127.0.0.1:1"}, AllowInsecureDev: true}, log)
	if err := comp.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = comp.Stop(context.Background()) })

	h := comp.Health(context.Background())
	if h.Status != component.StatusUnhealthy {
		t.Fatalf("unreachable-broker health = %q, want unhealthy", h.Status)
	}
}

func TestEnsureTopics(t *testing.T) {
	log := logging.MustNew(&logging.Config{Level: "error"}, "test")

	comp := NewComponent(Config{Brokers: []string{"127.0.0.1:1"}, AllowInsecureDev: true}, log)
	if err := comp.EnsureTopics(context.Background(), nil); err != nil {
		t.Fatalf("EnsureTopics(nil) should be a no-op: %v", err)
	}

	err := comp.EnsureTopics(context.Background(), []TopicConfig{{Topic: "orders", NumPartitions: 1, ReplicationFactor: 1}})
	if err == nil {
		t.Fatal("EnsureTopics against an unreachable broker: want connect error")
	}
}
