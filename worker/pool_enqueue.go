package worker

import (
	"context"
)

func (p *Pool[I, O]) enqueue(ctx context.Context, env taskEnvelope[I, O]) (*TaskHandle[O], error) {
	switch p.cfg.Overflow {
	case OverflowReject:
		select {
		case p.queue <- env:
			return env.handle, nil
		case <-ctx.Done():
			env.handle.Cancel()
			return nil, ctx.Err()
		case <-p.acceptCtx.Done():
			env.handle.Cancel()
			return nil, p.stoppedError()
		case <-p.poolCtx.Done():
			env.handle.Cancel()
			return nil, p.stoppedError()
		default:
			env.handle.Cancel()
			return nil, ErrQueueFull
		}
	case OverflowDropOldest:
		if cap(p.queue) == 0 {
			return p.enqueueBlocking(ctx, env)
		}
		select {
		case p.queue <- env:
			return env.handle, nil
		case <-ctx.Done():
			env.handle.Cancel()
			return nil, ctx.Err()
		case <-p.acceptCtx.Done():
			env.handle.Cancel()
			return nil, p.stoppedError()
		case <-p.poolCtx.Done():
			env.handle.Cancel()
			return nil, p.stoppedError()
		default:
		}

		select {
		case dropped := <-p.queue:
			p.failDroppedTask(dropped)
		case <-ctx.Done():
			env.handle.Cancel()
			return nil, ctx.Err()
		case <-p.acceptCtx.Done():
			env.handle.Cancel()
			return nil, p.stoppedError()
		case <-p.poolCtx.Done():
			env.handle.Cancel()
			return nil, p.stoppedError()
		default:
			// A worker drained the queue between probes; enqueue normally
			// and let the pool-wide queue semantics decide the outcome.
		}
		return p.enqueueBlocking(ctx, env)
	default:
		return p.enqueueBlocking(ctx, env)
	}
}

func (p *Pool[I, O]) enqueueBlocking(ctx context.Context, env taskEnvelope[I, O]) (*TaskHandle[O], error) {
	select {
	case p.queue <- env:
		return env.handle, nil
	case <-ctx.Done():
		env.handle.Cancel()
		return nil, ctx.Err()
	case <-p.acceptCtx.Done():
		env.handle.Cancel()
		return nil, p.stoppedError()
	case <-p.poolCtx.Done():
		env.handle.Cancel()
		return nil, p.stoppedError()
	}
}

func (p *Pool[I, O]) failDroppedTask(env taskEnvelope[I, O]) {
	env.handle.Cancel()
	var zero O
	droppedErr := ErrTaskDropped
	env.handle.emit(errorEvent[O](droppedErr))
	env.handle.complete(zero, droppedErr)
	p.taskWg.Done()
	p.failCount.Add(1)
}
