package stream

import (
	"context"
	"errors"
	"sync"
)

// pump owns the goroutines that feed a concurrent operator's channel. The first failure, including cancellation of the
// creating context, is delivered after the values already sent, and Close joins every goroutine before closing the
// sources, so no source is closed while its Next is running.
type pump[T any] struct {
	ctx     context.Context
	cancel  context.CancelFunc
	ch      chan result[T]
	closing chan struct{}
	wg      sync.WaitGroup
	once    sync.Once
	failure error
	sources []interface{ Close() error }

	closeOnce sync.Once
	closeErr  error
}

func newPump[T any](ctx context.Context, buffer int) *pump[T] {
	pumpCtx, cancel := context.WithCancel(ctx) //nolint:gosec // cancel is called by fail and close
	return &pump[T]{ctx: pumpCtx, cancel: cancel, ch: make(chan result[T], buffer), closing: make(chan struct{})}
}

// run starts fn as one of the pump's goroutines.
func (p *pump[T]) run(fn func()) { p.wg.Go(fn) }

// fail records the first failure and stops the other goroutines.
func (p *pump[T]) fail(err error) {
	p.once.Do(func() { p.failure = err })
	p.cancel()
}

// send delivers v unless the pump is stopping.
func (p *pump[T]) send(v T) bool {
	select {
	case p.ch <- result[T]{val: v, ok: true}:
		return true
	case <-p.ctx.Done():
		p.fail(p.ctx.Err())
		return false
	}
}

// forward pulls source into sink until the source ends or fails, or sink refuses a value.
func forward[I, O any](p *pump[O], source Iterator[I], sink func(I) bool) {
	for {
		val, ok, err := source.Next(p.ctx)
		if err != nil {
			p.fail(err)
			return
		}
		if !ok {
			// A canceled source may end without an error; that is not a complete stream.
			if ctxErr := p.ctx.Err(); ctxErr != nil {
				p.fail(ctxErr)
			}
			return
		}
		if !sink(val) {
			return
		}
	}
}

// seal closes the channel once every goroutine returned, after delivering the failure.
func (p *pump[T]) seal() {
	go func() {
		p.wg.Wait()
		if p.failure != nil {
			select {
			case p.ch <- result[T]{err: p.failure}:
			case <-p.closing:
			}
		}
		close(p.ch)
	}()
}

func (p *pump[T]) close() error {
	p.closeOnce.Do(func() {
		close(p.closing)
		p.cancel()
		p.wg.Wait()
		for _, source := range p.sources {
			p.closeErr = errors.Join(p.closeErr, source.Close())
		}
	})
	return p.closeErr
}

// results seals the pump and returns its channel, for operators that select on it directly.
func (p *pump[T]) results() <-chan result[T] {
	p.seal()
	return p.ch
}

func (p *pump[T]) iterator() Iterator[T] {
	return &channelIter[T]{ch: p.results(), closer: p.close}
}

// pumpSource feeds one source through a pump.
func pumpSource[T any](ctx context.Context, p *Pipeline[T], buffer int) *pump[T] {
	out := newPump[T](ctx, buffer)
	source := p.create(out.ctx) //nolint:contextcheck // derived from ctx by newPump
	out.sources = append(out.sources, source)
	out.run(func() { forward(out, source, out.send) })
	return out
}
