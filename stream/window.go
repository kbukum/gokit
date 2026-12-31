package stream

import (
	"context"
	"time"

	goerrors "github.com/kbukum/gokit/errors"
)

// TumblingWindow groups values into non-overlapping fixed-duration windows.
// Each window is emitted as a slice when its duration expires.
// The final partial window is emitted when the source is exhausted or fails; a failure follows it.
func TumblingWindow[T any](p *Pipeline[T], duration time.Duration) *Pipeline[[]T] {
	return &Pipeline[[]T]{
		create: func(ctx context.Context) Iterator[[]T] {
			source := pumpSource(ctx, p, 1)
			return &tumblingWindowIter[T]{ch: source.results(), duration: duration, close: source.close}
		},
	}
}

type tumblingWindowIter[T any] struct {
	ch       <-chan result[T]
	duration time.Duration
	close    func() error
	// window survives a Next canceled by its own context.
	window []T
	err    error
	done   bool
}

func (it *tumblingWindowIter[T]) Next(ctx context.Context) (result []T, ok bool, err error) {
	if it.done {
		return nil, false, it.err
	}

	timer := time.NewTimer(it.duration)
	defer timer.Stop()

	for {
		select {
		case r, open := <-it.ch:
			if !open || r.err != nil {
				it.done, it.err = true, r.err
				if len(it.window) > 0 {
					return it.take(), true, nil
				}
				return nil, false, it.err
			}
			it.window = append(it.window, r.val)

		case <-timer.C:
			if len(it.window) > 0 {
				return it.take(), true, nil
			}
			// Empty window — reset and keep waiting
			timer.Reset(it.duration)

		case <-ctx.Done():
			return nil, false, ctx.Err()
		}
	}
}

func (it *tumblingWindowIter[T]) take() []T {
	window := it.window
	it.window = nil
	return window
}

func (it *tumblingWindowIter[T]) Close() error { return it.close() }

// SlidingWindow emits overlapping windows based on a time extraction function.
// windowSize is the duration of each window. slideBy is how far each window advances.
// Both must be positive.
//
// Values must arrive in time order.
// Each emitted slice contains all values whose timestamp falls within [windowStart, windowStart+windowSize).
// Empty windows are skipped, and windows keep sliding after the source ends until every value left them.
func SlidingWindow[T any](p *Pipeline[T], timeFn func(T) time.Time, windowSize, slideBy time.Duration) *Pipeline[[]T] {
	return &Pipeline[[]T]{
		create: func(ctx context.Context) Iterator[[]T] {
			return &slidingWindowIter[T]{
				source:     p.create(ctx),
				timeFn:     timeFn,
				windowSize: windowSize,
				slideBy:    slideBy,
			}
		},
	}
}

type slidingWindowIter[T any] struct {
	source     Iterator[T]
	timeFn     func(T) time.Time
	windowSize time.Duration
	slideBy    time.Duration
	buffer     []T
	windowEnd  time.Time
	started    bool
	exhausted  bool
}

func (it *slidingWindowIter[T]) Next(ctx context.Context) (result []T, ok bool, err error) {
	if it.windowSize <= 0 || it.slideBy <= 0 {
		return nil, false, goerrors.InvalidInput("window", "window size and slide must be positive")
	}

	for {
		// Pull until a value at or past the window end shows the window is complete.
		for !it.exhausted && (len(it.buffer) == 0 || it.timeFn(it.buffer[len(it.buffer)-1]).Before(it.windowEnd)) {
			val, ok, err := it.source.Next(ctx)
			if err != nil {
				return nil, false, err
			}
			if !ok {
				it.exhausted = true
				break
			}
			if !it.started {
				it.windowEnd = it.timeFn(val).Add(it.windowSize)
				it.started = true
			}
			it.buffer = append(it.buffer, val)
		}

		if len(it.buffer) == 0 {
			return nil, false, nil
		}

		// Jump over empty windows.
		if first := it.timeFn(it.buffer[0]); !first.Before(it.windowEnd) {
			it.windowEnd = it.windowEnd.Add((first.Sub(it.windowEnd)/it.slideBy + 1) * it.slideBy)
			continue
		}

		windowStart := it.windowEnd.Add(-it.windowSize)
		var window []T
		for _, v := range it.buffer {
			ts := it.timeFn(v)
			if !ts.Before(windowStart) && ts.Before(it.windowEnd) {
				window = append(window, v)
			}
		}

		// Advance window
		it.windowEnd = it.windowEnd.Add(it.slideBy)

		// Remove values that are before the new window start
		newStart := it.windowEnd.Add(-it.windowSize)
		kept := it.buffer[:0]
		for _, v := range it.buffer {
			if !it.timeFn(v).Before(newStart) {
				kept = append(kept, v)
			}
		}
		it.buffer = kept

		if len(window) > 0 {
			return window, true, nil
		}
	}
}

func (it *slidingWindowIter[T]) Close() error { return it.source.Close() }
