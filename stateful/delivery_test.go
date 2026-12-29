package stateful

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

type sink struct {
	fail    bool
	batches [][]int
}

func (s *sink) deliver(_ context.Context, values []int) error {
	if s.fail {
		return errors.New("sink unavailable")
	}
	s.batches = append(s.batches, slices.Clone(values))
	return nil
}

func TestAutoFlushFailureKeepsValuesForTheNextFlush(t *testing.T) {
	s := &sink{fail: true}
	acc := NewAccumulator(NewMemoryStore[int](), Config[int]{Triggers: []Trigger[int]{SizeTrigger[int](2)}, OnFlush: s.deliver})
	ctx := context.Background()

	if err := acc.Append(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if err := acc.Append(ctx, 2); !errors.Is(err, ErrFlushFailed) {
		t.Fatalf("Append = %v, want ErrFlushFailed", err)
	}
	if size, err := acc.Size(ctx); err != nil || size != 2 {
		t.Fatalf("Size = %d, %v, want the undelivered values kept", size, err)
	}

	s.fail = false
	if err := acc.Append(ctx, 3); err != nil {
		t.Fatal(err)
	}
	if len(s.batches) != 1 || !slices.Equal(s.batches[0], []int{1, 2, 3}) {
		t.Fatalf("batches = %v, want one batch with every value", s.batches)
	}
}

func TestAutoFlushWithoutHandlerKeepsValues(t *testing.T) {
	acc := NewAccumulator(NewMemoryStore[int](), Config[int]{Triggers: []Trigger[int]{SizeTrigger[int](1)}})
	ctx := context.Background()
	if err := acc.Append(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if size, err := acc.Size(ctx); err != nil || size != 1 {
		t.Fatalf("Size = %d, %v, want the value kept", size, err)
	}
}

func TestCloseDeliversRemainingValues(t *testing.T) {
	s := &sink{fail: true}
	acc := NewAccumulator(NewMemoryStore[int](), Config[int]{OnFlush: s.deliver})
	ctx := context.Background()
	if err := acc.Append(ctx, 1); err != nil {
		t.Fatal(err)
	}

	if err := acc.Close(ctx); !errors.Is(err, ErrFlushFailed) {
		t.Fatalf("Close = %v, want ErrFlushFailed", err)
	}
	s.fail = false
	if err := acc.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if len(s.batches) != 1 || !slices.Equal(s.batches[0], []int{1}) {
		t.Fatalf("batches = %v, want the retried close to deliver", s.batches)
	}
}

func TestManagerExpiryAndCloseDeliverValues(t *testing.T) {
	s := &sink{}
	mgr := NewManager(func(string) *Accumulator[int] {
		return NewAccumulator(NewMemoryStore[int](), Config[int]{TTL: time.Nanosecond, OnFlush: s.deliver})
	}, 0)
	ctx := context.Background()

	if err := mgr.Append(ctx, "a", 1); err != nil {
		t.Fatal(err)
	}
	for mgr.Cleanup() == 0 {
		time.Sleep(time.Millisecond)
	}
	if err := mgr.Append(ctx, "a", 2); err != nil {
		t.Fatalf("Append after expiry: %v", err)
	}
	if err := mgr.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if !slices.EqualFunc(s.batches, [][]int{{1}, {2}}, slices.Equal) {
		t.Fatalf("batches = %v, want every value delivered", s.batches)
	}
}

func TestManagerAppendReplacesExpiredAccumulator(t *testing.T) {
	mgr := NewManager(func(string) *Accumulator[int] {
		return NewAccumulator(NewMemoryStore[int](), Config[int]{})
	}, 0)
	ctx := context.Background()
	stale := mgr.GetOrCreate("a")
	if err := stale.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if err := mgr.Append(ctx, "a", 1); err != nil {
		t.Fatalf("Append = %v, want a fresh accumulator", err)
	}
}
