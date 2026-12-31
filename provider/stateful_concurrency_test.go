package provider_test

import (
	"context"
	"sync"
	"testing"

	"github.com/kbukum/gokit/provider"
)

type countingProvider struct{}

func (countingProvider) Name() string                     { return "count" }
func (countingProvider) IsAvailable(context.Context) bool { return true }
func (countingProvider) Execute(_ context.Context, seen int) (int, error) {
	return seen + 1, nil
}

func TestStatefulSerializesUpdatesPerKey(t *testing.T) {
	store := provider.NewMemoryStore[int]()
	stateful := provider.NewStateful(provider.StatefulConfig[int, int, int]{
		Inner:   countingProvider{},
		Store:   store,
		KeyFunc: func(int) string { return "session" },
		Inject: func(_ int, state *int) int {
			if state == nil {
				return 0
			}
			return *state
		},
		Extract: func(_, out int) *int { return &out },
	})

	var wg sync.WaitGroup
	for range 100 {
		wg.Go(func() {
			if _, err := stateful.Execute(context.Background(), 0); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()

	got, err := store.Load(context.Background(), "session")
	if err != nil || got == nil || *got != 100 {
		t.Fatalf("state = %v (%v), want 100 updates", got, err)
	}
}
