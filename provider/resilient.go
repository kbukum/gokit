package provider

import (
	"context"

	"github.com/kbukum/gokit/resilience"
)

// WithResilience wraps a RequestResponse provider with a [resilience.Policy] built from cfg. Nil config fields are
// skipped. Empty config returns the provider unchanged; invalid config returns an error and no wrapper.
func WithResilience[I, O any](p RequestResponse[I, O], cfg ResilienceConfig) (RequestResponse[I, O], error) {
	if cfg.IsEmpty() {
		return p, nil
	}
	policy, err := BuildResilience(cfg)
	if err != nil {
		return nil, err
	}
	return &resilientRR[I, O]{inner: p, policy: policy}, nil
}

// WithStreamResilience wraps a Stream provider with resilience middleware.
// Resilience is applied to the Execute call that opens the stream.
// Individual Next() calls on the returned Iterator are NOT wrapped.
func WithStreamResilience[I, O any](p Stream[I, O], cfg ResilienceConfig) (Stream[I, O], error) {
	if cfg.IsEmpty() {
		return p, nil
	}
	policy, err := BuildResilience(cfg)
	if err != nil {
		return nil, err
	}
	return &resilientStream[I, O]{inner: p, policy: policy}, nil
}

// WithSinkResilience wraps a Sink provider with resilience middleware around Send.
func WithSinkResilience[I any](p Sink[I], cfg ResilienceConfig) (Sink[I], error) {
	if cfg.IsEmpty() {
		return p, nil
	}
	policy, err := BuildResilience(cfg)
	if err != nil {
		return nil, err
	}
	return &resilientSink[I]{inner: p, policy: policy}, nil
}

// WithDuplexResilience wraps a Duplex provider with resilience middleware around Open. Retry is not applied —
// persistent connections should reconnect at a higher level.
func WithDuplexResilience[I, O any](p Duplex[I, O], cfg ResilienceConfig) (Duplex[I, O], error) {
	if cfg.IsEmpty() {
		return p, nil
	}
	policy, err := BuildResilience(cfg)
	if err != nil {
		return nil, err
	}
	return &resilientDuplex[I, O]{inner: p, policy: policy}, nil
}

// --- RequestResponse wrapper ---

type resilientRR[I, O any] struct {
	inner  RequestResponse[I, O]
	policy *resilience.Policy
}

func (r *resilientRR[I, O]) Name() string                         { return r.inner.Name() }
func (r *resilientRR[I, O]) IsAvailable(ctx context.Context) bool { return r.inner.IsAvailable(ctx) }

func (r *resilientRR[I, O]) Execute(ctx context.Context, input I) (O, error) {
	return resilience.Execute(ctx, r.policy, func(callCtx context.Context) (O, error) {
		return r.inner.Execute(callCtx, input)
	})
}

// --- Stream wrapper ---

type resilientStream[I, O any] struct {
	inner  Stream[I, O]
	policy *resilience.Policy
}

func (r *resilientStream[I, O]) Name() string { return r.inner.Name() }
func (r *resilientStream[I, O]) IsAvailable(ctx context.Context) bool {
	return r.inner.IsAvailable(ctx)
}

func (r *resilientStream[I, O]) Execute(ctx context.Context, input I) (Iterator[O], error) {
	// The iterator outlives admission, so it gets the caller's context rather than the policy's.
	return resilience.Execute(ctx, r.policy, func(context.Context) (Iterator[O], error) {
		return r.inner.Execute(ctx, input)
	})
}

// --- Sink wrapper ---

type resilientSink[I any] struct {
	inner  Sink[I]
	policy *resilience.Policy
}

func (r *resilientSink[I]) Name() string                         { return r.inner.Name() }
func (r *resilientSink[I]) IsAvailable(ctx context.Context) bool { return r.inner.IsAvailable(ctx) }

func (r *resilientSink[I]) Send(ctx context.Context, input I) error {
	_, err := resilience.Execute(ctx, r.policy, func(callCtx context.Context) (struct{}, error) {
		return struct{}{}, r.inner.Send(callCtx, input)
	})
	return err
}

// --- Duplex wrapper ---

type resilientDuplex[I, O any] struct {
	inner  Duplex[I, O]
	policy *resilience.Policy
}

func (r *resilientDuplex[I, O]) Name() string { return r.inner.Name() }
func (r *resilientDuplex[I, O]) IsAvailable(ctx context.Context) bool {
	return r.inner.IsAvailable(ctx)
}

func (r *resilientDuplex[I, O]) Open(ctx context.Context) (DuplexStream[I, O], error) {
	// Duplex skips retry, and the stream outlives admission, so it gets the caller's context.
	return resilience.ExecuteWithRetry(ctx, r.policy, nil, func(context.Context) (DuplexStream[I, O], error) {
		return r.inner.Open(ctx)
	})
}
