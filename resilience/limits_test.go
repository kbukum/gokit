package resilience_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	apperr "github.com/kbukum/gokit/errors"
	"github.com/kbukum/gokit/resilience"
)

func TestRateLimiterBelowOnePerSecondAdmitsCalls(t *testing.T) {
	t.Parallel()
	rl := resilience.NewRateLimiter(resilience.RateLimiterConfig{Rate: 0.5})
	if rl.Burst() != 1 || !rl.Allow() {
		t.Fatalf("burst = %d, want one admissible call", rl.Burst())
	}
}

func TestRateLimiterRejectsRequestsAboveBurst(t *testing.T) {
	t.Parallel()
	rl := resilience.NewRateLimiter(resilience.RateLimiterConfig{Rate: 1000, Burst: 2})
	var appErr *apperr.AppError
	if err := rl.WaitN(context.Background(), 3); !errors.As(err, &appErr) || appErr.Code != apperr.ErrCodeInvalidInput {
		t.Fatalf("WaitN(3) = %v, want invalid input", err)
	}
	if rl.Tokens() < 2 {
		t.Fatalf("tokens = %v, want none reserved", rl.Tokens())
	}
}

func TestDefaultRetryIfFollowsTypedErrors(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		err  error
		want bool
	}{
		"untyped":          {errors.New("reset"), true},
		"unavailable":      {apperr.ServiceUnavailable("db"), true},
		"wrapped notfound": {fmt.Errorf("load: %w", apperr.NotFound("user", "1")), false},
		"invalid input":    {apperr.InvalidInput("id", "bad"), false},
		"canceled":         {fmt.Errorf("call: %w", context.Canceled), false},
	} {
		if got := resilience.DefaultRetryIf(tc.err); got != tc.want {
			t.Errorf("%s: DefaultRetryIf = %v, want %v", name, got, tc.want)
		}
	}
}
