package stream

import (
	"context"
	"time"
)

// Debounce waits for silence of the given duration after the last value before emitting.
// If a new value arrives during the quiet period, the timer resets
// and only the latest value is emitted.
//
// Useful for "wait until input stops" patterns (e.g., search-as-you-type, batching rapid events).
func Debounce[T any](p *Pipeline[T], duration time.Duration) *Pipeline[T] {
	return &Pipeline[T]{
		create: func(ctx context.Context) Iterator[T] {
			source := pumpSource(ctx, p, 1)
			return &debounceIter[T]{ch: source.results(), duration: duration, close: source.close}
		},
	}
}

type debounceIter[T any] struct {
	ch       <-chan result[T]
	duration time.Duration
	close    func() error
	err      error
	done     bool
}

func (it *debounceIter[T]) Next(ctx context.Context) (result T, ok bool, err error) {
	var latest T
	if it.done {
		return latest, false, it.err
	}
	hasValue := false
	timer := time.NewTimer(it.duration)
	defer timer.Stop()

	for {
		select {
		case r, open := <-it.ch:
			if !open || r.err != nil {
				it.done, it.err = true, r.err
				if hasValue {
					return latest, true, nil
				}
				var zero T
				return zero, false, it.err
			}
			latest = r.val
			hasValue = true
			// Reset the timer — new value arrived
			timer.Reset(it.duration)

		case <-timer.C:
			if hasValue {
				return latest, true, nil
			}
			// No value yet, keep waiting
			timer.Reset(it.duration)

		case <-ctx.Done():
			var zero T
			return zero, false, ctx.Err()
		}
	}
}

func (it *debounceIter[T]) Close() error { return it.close() }
