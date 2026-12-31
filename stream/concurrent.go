package stream

import (
	"context"
)

// Buffer adds a buffered channel between pipeline stages.
// This decouples the production rate from the consumption rate.
// Close waits for the upstream Next in progress, which must honor its context.
func Buffer[T any](p *Pipeline[T], size int) *Pipeline[T] {
	if size <= 0 {
		size = 1
	}
	return &Pipeline[T]{
		create: func(ctx context.Context) Iterator[T] {
			return pumpSource(ctx, p, size).iterator()
		},
	}
}

// Parallel applies fn to each value concurrently with up to n workers. Order is NOT preserved.
// Use Map for ordered processing.
func Parallel[I, O any](p *Pipeline[I], n int, fn func(context.Context, I) (O, error)) *Pipeline[O] {
	if n <= 0 {
		n = 1
	}
	return &Pipeline[O]{
		create: func(ctx context.Context) Iterator[O] {
			out := newPump[O](ctx, n)
			source := p.create(out.ctx) //nolint:contextcheck // derived from ctx by newPump
			out.sources = append(out.sources, source)
			in := make(chan I, n)

			out.run(func() {
				defer close(in)
				forward(out, source, func(val I) bool {
					select {
					case in <- val:
						return true
					case <-out.ctx.Done():
						out.fail(out.ctx.Err())
						return false
					}
				})
			})

			for range n {
				out.run(func() {
					for val := range in {
						if err := out.ctx.Err(); err != nil {
							out.fail(err)
							return
						}
						o, err := fn(out.ctx, val)
						if err != nil {
							out.fail(err)
							return
						}
						if !out.send(o) {
							return
						}
					}
				})
			}

			return out.iterator()
		},
	}
}

// Merge combines multiple pipelines concurrently.
// Values are yielded as they become available from any source. Order is NOT preserved.
// The first failing source stops the others.
func Merge[T any](pipelines ...*Pipeline[T]) *Pipeline[T] {
	return &Pipeline[T]{
		create: func(ctx context.Context) Iterator[T] {
			out := newPump[T](ctx, len(pipelines))
			for _, p := range pipelines {
				source := p.create(out.ctx) //nolint:contextcheck // derived from ctx by newPump
				out.sources = append(out.sources, source)
				out.run(func() { forward(out, source, out.send) })
			}
			return out.iterator()
		},
	}
}
