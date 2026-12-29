package stream

import (
	"context"
	"time"
)

// Batch collects up to size values or waits timeout since the first value (whichever comes first),
// then emits them as a slice.
//
// size=0 means collect until timeout. timeout=0 means collect until size. Both zero is invalid
// and defaults to size=1. A source failure is returned after the partial batch.
//
// Named Batch (not Buffer) because pipeline.Buffer already exists for channel-based decoupling between stages.
func Batch[T any](p *Pipeline[T], size int, timeout time.Duration) *Pipeline[[]T] {
	return batch(p, size, timeout, newRealBatchTimer)
}

func batch[T any](p *Pipeline[T], size int, timeout time.Duration, newTimer func() batchTimer) *Pipeline[[]T] {
	if size <= 0 && timeout <= 0 {
		size = 1
	}
	return &Pipeline[[]T]{
		create: func(ctx context.Context) Iterator[[]T] {
			if timeout <= 0 {
				return &batchIter[T]{source: p.create(ctx), size: size}
			}
			source := pumpSource(ctx, p, 0)
			return &timedBatchIter[T]{items: source.results(), close: source.close, size: size, timeout: timeout, timer: newTimer()}
		},
	}
}

// batchIter batches by size alone, pulling the source directly.
type batchIter[T any] struct {
	source Iterator[T]
	size   int
	err    error
	done   bool
}

func (it *batchIter[T]) Next(ctx context.Context) (result []T, ok bool, err error) {
	if it.done {
		return nil, false, it.err
	}
	var batch []T
	for len(batch) < it.size {
		val, ok, err := it.source.Next(ctx)
		if err != nil || !ok {
			it.done, it.err = true, err
			break
		}
		batch = append(batch, val)
	}
	if len(batch) > 0 {
		return batch, true, nil
	}
	return nil, false, it.err
}

func (it *batchIter[T]) Close() error { return it.source.Close() }

// timedBatchIter batches values from a pumped source so the timeout can elapse while the source is idle.
type timedBatchIter[T any] struct {
	items   <-chan result[T]
	close   func() error
	size    int
	timeout time.Duration
	timer   batchTimer
	// pending survives a Next canceled by its own context.
	pending []T
	err     error
	done    bool
}

func (it *timedBatchIter[T]) Next(ctx context.Context) (result []T, ok bool, err error) {
	if it.done {
		return nil, false, it.err
	}
	for {
		if it.size > 0 && len(it.pending) >= it.size {
			return it.flush(), true, nil
		}
		select {
		case r, open := <-it.items:
			if !open || r.err != nil {
				it.done, it.err = true, r.err
				if len(it.pending) > 0 {
					return it.flush(), true, nil
				}
				return nil, false, it.err
			}
			it.pending = append(it.pending, r.val)
			if len(it.pending) == 1 {
				it.timer.reset(it.timeout)
			}
		case <-it.timer.C():
			if len(it.pending) > 0 {
				return it.flush(), true, nil
			}
		case <-ctx.Done():
			return nil, false, ctx.Err()
		}
	}
}

func (it *timedBatchIter[T]) flush() []T {
	it.timer.stop()
	batch := it.pending
	it.pending = nil
	return batch
}

func (it *timedBatchIter[T]) Close() error {
	it.timer.stop()
	return it.close()
}
