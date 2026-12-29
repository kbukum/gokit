package provider

import "github.com/kbukum/gokit/resilience"

// ResilienceConfig bundles optional resilience policies for a provider. Nil fields are skipped —
// if all fields are nil, resilience wrapping is a no-op.
type ResilienceConfig struct {
	// CircuitBreaker prevents cascading failures by stopping calls after repeated errors.
	CircuitBreaker *resilience.CircuitBreakerConfig
	// Retry automatically retries failed calls with exponential backoff.
	Retry *resilience.RetryConfig
	// RateLimiter limits the rate of calls using a token bucket algorithm.
	RateLimiter *resilience.RateLimiterConfig
	// Bulkhead limits concurrent calls to prevent resource exhaustion.
	Bulkhead *resilience.BulkheadConfig
}

// IsEmpty returns true if no resilience policies are configured.
func (c ResilienceConfig) IsEmpty() bool {
	return c.CircuitBreaker == nil && c.Retry == nil && c.RateLimiter == nil && c.Bulkhead == nil
}

// BuildResilience returns the [resilience.Policy] for cfg, whose breaker, bulkhead and limiter state persists across
// calls. Invalid configuration returns an error.
func BuildResilience(cfg ResilienceConfig) (*resilience.Policy, error) {
	policy := &resilience.Policy{
		CircuitBreaker: cfg.CircuitBreaker,
		Retry:          cfg.Retry,
		RateLimiter:    cfg.RateLimiter,
		Bulkhead:       cfg.Bulkhead,
	}
	if err := policy.Validate(); err != nil {
		return nil, err
	}
	return policy, nil
}
