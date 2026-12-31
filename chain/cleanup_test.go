package chain_test

import (
	"context"
	"errors"
	"testing"

	"github.com/kbukum/gokit/chain"
)

func TestCleanupsRunWithALiveContextAfterCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var cleanupErr error
	first := chain.NewStep("a", "a", func(_ chain.StepContext, v int) (int, error) { return v, nil }).
		WithCleanup(func(ctx context.Context) error {
			cleanupErr = ctx.Err()
			return nil
		})
	second := chain.NewStep("b", "b", func(_ chain.StepContext, v int) (int, error) {
		cancel()
		return 0, context.Canceled
	})

	c := chain.Then(chain.Then(chain.New[int](), first), second).Build()
	if _, err := c.Execute(ctx, 1, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	if cleanupErr != nil {
		t.Fatalf("cleanup context err = %v, want a live context", cleanupErr)
	}
}
