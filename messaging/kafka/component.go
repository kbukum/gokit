package kafka

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"sync"
	"time"

	kafkago "github.com/segmentio/kafka-go"

	"github.com/kbukum/gokit/component"
	"github.com/kbukum/gokit/logging"
	"github.com/kbukum/gokit/messaging"
)

// ManagedConsumer is a consumer the component starts, stops and reports. *messaging.ManagedConsumer implements it.
type ManagedConsumer interface {
	component.Component
	Topic() string
}

// Component runs an injected Producer and managed consumers and implements component.Component.
type Component struct {
	cfg       Config
	log       *logging.Logger
	producer  messaging.ProducerCloser
	consumers []ManagedConsumer
	mu        sync.Mutex
	running   bool
}

// ensure Component satisfies component.Component
var _ component.Component = (*Component)(nil)

// NewComponent creates a Kafka component for use with the component registry.
func NewComponent(cfg Config, log *logging.Logger) *Component {
	return &Component{
		cfg: cfg,
		log: log.WithComponent("kafka"),
	}
}

// SetProducer injects a producer into the component. Must be called before Start.
func (c *Component) SetProducer(p messaging.ProducerCloser) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.producer = p
}

// AddConsumer injects a consumer into the component, which owns it from then on. If the component is already running, the consumer is started immediately.
func (c *Component) AddConsumer(ctx context.Context, mc ManagedConsumer) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.consumers = append(c.consumers, mc)

	if c.running {
		return mc.Start(ctx)
	}
	return nil
}

// Producer returns the underlying ProducerCloser, or nil if not set.
func (c *Component) Producer() messaging.ProducerCloser {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.producer
}

// Name returns the component name.
func (c *Component) Name() string { return "kafka" }

// Start starts all injected consumers. If one fails to start, the component stops and returns the error.
func (c *Component) Start(ctx context.Context) error {
	c.mu.Lock()
	if c.running {
		c.mu.Unlock()
		return nil
	}
	c.running = true
	var startErr error
	for _, mc := range c.consumers {
		if err := mc.Start(ctx); err != nil {
			startErr = fmt.Errorf("kafka: start consumer %s: %w", mc.Topic(), err)
			break
		}
	}
	c.mu.Unlock()

	if startErr != nil {
		return errors.Join(startErr, c.Stop(context.WithoutCancel(ctx)))
	}
	c.log.DebugCtx(ctx, "Kafka component started")
	return nil
}

// Stop stops the consumers in parallel, each within ctx, then closes the producer. Consumers and handlers may call the component while it stops.
func (c *Component) Stop(ctx context.Context) error {
	c.mu.Lock()
	consumers, producer, running := c.consumers, c.producer, c.running
	c.consumers, c.running = nil, false
	if running {
		c.producer = nil
	}
	c.mu.Unlock()

	if running {
		c.log.DebugCtx(ctx, "Kafka component stopping")
	}
	errs := make([]error, len(consumers)+1)
	var wg sync.WaitGroup
	for i, mc := range consumers {
		wg.Go(func() { errs[i] = mc.Stop(ctx) })
	}
	wg.Wait()

	if running && producer != nil {
		errs[len(consumers)] = producer.Close()
	}
	return errors.Join(errs...)
}

// BrokerHealth represents individual broker health status.
type BrokerHealth struct {
	Address string        `json:"address"`
	Status  string        `json:"status"` // "healthy", "unhealthy", "degraded"
	Error   string        `json:"error,omitempty"`
	Latency time.Duration `json:"latency"`
}

// Health checks broker connectivity by dialing all configured brokers, and reports unhealthy consumers.
// Returns degraded status when some (but not all) brokers are unreachable or a consumer is not healthy.
func (c *Component) Health(ctx context.Context) component.Health {
	c.mu.Lock()
	running := c.running
	cfg := c.cfg
	consumers := slices.Clone(c.consumers)
	c.mu.Unlock()

	if !running {
		return component.Health{
			Name:    c.Name(),
			Status:  component.StatusUnhealthy,
			Message: "kafka not started",
		}
	}

	health := c.brokerHealth(ctx, &cfg)
	for _, mc := range consumers {
		h := mc.Health(ctx)
		if h.Status == component.StatusHealthy {
			continue
		}
		if health.Status == component.StatusHealthy || h.Status == component.StatusUnhealthy {
			health.Status = h.Status
		}
		health.Message = strings.TrimPrefix(health.Message+"; "+fmt.Sprintf("%s: %s", h.Name, h.Message), "; ")
	}
	return health
}

func (c *Component) brokerHealth(ctx context.Context, cfg *Config) component.Health {
	if len(cfg.Brokers) == 0 {
		return component.Health{
			Name:    c.Name(),
			Status:  component.StatusUnhealthy,
			Message: "no brokers configured",
		}
	}

	dialer, err := CreateDialer(cfg)
	if err != nil {
		return component.Health{
			Name:    c.Name(),
			Status:  component.StatusUnhealthy,
			Message: fmt.Sprintf("dialer: %v", err),
		}
	}

	healthy := 0
	var issues []string
	for _, broker := range cfg.Brokers {
		bh := c.checkBroker(ctx, dialer, broker)
		if bh.Status == "healthy" {
			healthy++
		} else if bh.Error != "" {
			issues = append(issues, fmt.Sprintf("%s: %s", bh.Address, bh.Error))
		}
	}

	total := len(cfg.Brokers)
	switch {
	case healthy == total:
		return component.Health{
			Name:   c.Name(),
			Status: component.StatusHealthy,
		}
	case healthy > 0:
		return component.Health{
			Name:    c.Name(),
			Status:  component.StatusDegraded,
			Message: fmt.Sprintf("%d/%d brokers healthy; %s", healthy, total, strings.Join(issues, "; ")),
		}
	default:
		return component.Health{
			Name:    c.Name(),
			Status:  component.StatusUnhealthy,
			Message: fmt.Sprintf("no brokers available; %s", strings.Join(issues, "; ")),
		}
	}
}

func (c *Component) checkBroker(ctx context.Context, dialer *kafkago.Dialer, addr string) BrokerHealth {
	bh := BrokerHealth{Address: addr}
	start := time.Now()

	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		bh.Status = "unhealthy"
		bh.Error = err.Error()
		bh.Latency = time.Since(start)
		return bh
	}
	defer conn.Close() //nolint:errcheck // Error on close is safe to ignore for read operations

	if _, err := conn.Brokers(); err != nil {
		bh.Status = "degraded"
		bh.Error = err.Error()
	} else {
		bh.Status = "healthy"
	}

	bh.Latency = time.Since(start)
	return bh
}

// Describe returns infrastructure summary info for the bootstrap display.
func (c *Component) Describe() component.Description {
	c.mu.Lock()
	defer c.mu.Unlock()

	details := fmt.Sprintf("brokers=%v", c.cfg.Brokers)
	topics := make([]string, 0, len(c.consumers))
	for _, cr := range c.consumers {
		topics = append(topics, cr.Topic())
	}
	if len(topics) > 0 {
		details += fmt.Sprintf(" topics=%v", topics)
	}
	if c.producer != nil {
		details += " producer=yes"
	}
	return component.Description{
		Name:    "Kafka",
		Type:    "kafka",
		Details: details,
	}
}

// TopicConfig defines configuration for topic auto-creation.
type TopicConfig struct {
	Topic             string
	NumPartitions     int
	ReplicationFactor int
}

// EnsureTopics creates Kafka topics if they don't already exist.
// This is safe to call multiple times — existing topics are silently skipped.
func (c *Component) EnsureTopics(ctx context.Context, topics []TopicConfig) error {
	if len(topics) == 0 || len(c.cfg.Brokers) == 0 {
		return nil
	}

	dialer, err := CreateDialer(&c.cfg)
	if err != nil {
		return fmt.Errorf("kafka ensure topics: dialer: %w", err)
	}

	conn, err := dialer.DialContext(ctx, "tcp", c.cfg.Brokers[0])
	if err != nil {
		return fmt.Errorf("kafka ensure topics: connect: %w", err)
	}
	defer conn.Close() //nolint:errcheck // best-effort close; main errors are returned from topic operations

	// Get the controller broker for topic creation
	controller, err := conn.Controller()
	if err != nil {
		return fmt.Errorf("kafka ensure topics: controller: %w", err)
	}
	controllerAddr := net.JoinHostPort(controller.Host, fmt.Sprintf("%d", controller.Port))

	controllerConn, err := dialer.DialContext(ctx, "tcp", controllerAddr)
	if err != nil {
		return fmt.Errorf("kafka ensure topics: controller connect: %w", err)
	}
	defer controllerConn.Close() //nolint:errcheck // best-effort close; main errors are returned from topic operations

	specs := make([]kafkago.TopicConfig, 0, len(topics))
	for _, t := range topics {
		partitions := t.NumPartitions
		if partitions <= 0 {
			partitions = 1
		}
		replication := t.ReplicationFactor
		if replication <= 0 {
			replication = 1
		}
		specs = append(specs, kafkago.TopicConfig{
			Topic:             t.Topic,
			NumPartitions:     partitions,
			ReplicationFactor: replication,
		})
	}

	err = controllerConn.CreateTopics(specs...)
	if err != nil {
		return fmt.Errorf("kafka ensure topics: create: %w", err)
	}

	created := make([]string, len(topics))
	for i, t := range topics {
		created[i] = t.Topic
	}
	c.log.DebugCtx(ctx, "Kafka topics ensured", map[string]any{
		"topics": created,
	})

	return nil
}
