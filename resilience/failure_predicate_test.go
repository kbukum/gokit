package resilience_test

import (
	"errors"
	"testing"

	apperrors "github.com/kbukum/gokit/errors"
	"github.com/kbukum/gokit/resilience"
)

func TestCircuitBreakerCountsOnlyDependencyFailures(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		err   error
		state resilience.State
	}{
		"not found":     {err: apperrors.NotFound("order", "1"), state: resilience.StateClosed},
		"invalid input": {err: apperrors.InvalidInput("id", "bad"), state: resilience.StateClosed},
		"unavailable":   {err: apperrors.ServiceUnavailable("db"), state: resilience.StateOpen},
		"rate limited":  {err: apperrors.RateLimited(), state: resilience.StateOpen},
		"unknown":       {err: errors.New("boom"), state: resilience.StateOpen},
	}
	for name, tc := range cases {
		cb := resilience.NewCircuitBreaker(resilience.CircuitBreakerConfig{MaxFailures: 1})
		_ = cb.Execute(func() error { return tc.err })
		if cb.State() != tc.state {
			t.Errorf("%s: state = %s, want %s", name, cb.State(), tc.state)
		}
	}

	custom := resilience.NewCircuitBreaker(resilience.CircuitBreakerConfig{MaxFailures: 1, IsFailure: func(error) bool { return false }})
	_ = custom.Execute(func() error { return errors.New("boom") })
	if custom.State() != resilience.StateClosed {
		t.Errorf("custom predicate ignored: %s", custom.State())
	}
}
