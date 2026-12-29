package stateful

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

// ErrAccumulatorClosed is returned by write operations (Append, Touch) invoked
// after the accumulator has been closed. It lets callers detect a closed
// accumulator instead of silently writing into a store whose Close only
// released resources without rejecting later use.
var ErrAccumulatorClosed = errors.New("stateful: accumulator closed")

// ErrFlushFailed reports that the flush handler rejected values an automatic flush, expiry or close tried to
// deliver. The values stay in the accumulator and are delivered again, so callers must not append them a second time.
var ErrFlushFailed = errors.New("stateful: flush failed")

// Accumulator accumulates values of type V with configurable flushing.
// Thread-safe for concurrent Append operations.
//
// After Close, the accumulator enforces a closed-state contract: mutating
// operations (Append, Flush, Touch) return [ErrAccumulatorClosed] and never
// touch the released store. Close holds the accumulator lock across delivery
// and store close and mutating operations take that same lock, so no
// mutating operation crosses the shutdown boundary and a concurrent second
// Close blocks until the first completes. Read operations (Size, Measure,
// IsExpired) are lock-free and best-effort: after Close they observe whatever
// the closed store reports (typically empty) rather than failing.
type Accumulator[V any] struct {
	store     Store[V]
	config    Config[V]
	measurer  Measurer[V]
	created   time.Time
	lastFlush time.Time
	closed    bool
	closeErr  error
	mu        sync.RWMutex
	// retained holds values an automatic delivery failed for; written under mu.
	retained atomic.Pointer[[]V]
}

// NewAccumulator creates a new accumulator with the given store and configuration.
// If no Measurer is provided in options, CountMeasurer is used by default.
func NewAccumulator[V any](store Store[V], config Config[V], opts ...Option[V]) *Accumulator[V] {
	acc := &Accumulator[V]{
		store:    store,
		config:   config,
		measurer: CountMeasurer[V](), // default
		created:  time.Now(),
	}

	// Apply options
	for _, opt := range opts {
		opt(acc)
	}

	return acc
}

// Option is a functional option for configuring an Accumulator.
type Option[V any] func(*Accumulator[V])

// WithMeasurer sets a custom measurer for the accumulator.
func WithMeasurer[V any](m Measurer[V]) Option[V] {
	return func(acc *Accumulator[V]) {
		acc.measurer = m
	}
}

// Append adds a value to the accumulator. If MaxSize is configured and exceeded,
// oldest values are evicted (FIFO). After appending, triggers are checked
// and the accumulator may flush automatically.
//
// If KeepAlive is enabled, this resets the TTL.
func (a *Accumulator[V]) Append(ctx context.Context, value V) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return ErrAccumulatorClosed
	}

	// Handle keep-alive
	if a.config.KeepAlive {
		if err := a.store.Touch(ctx); err != nil {
			return fmt.Errorf("accumulator touch: %w", err)
		}
	}

	// Append with FIFO if MaxSize configured
	if a.config.MaxSize > 0 {
		evicted, err := a.store.AppendFIFO(ctx, value, a.config.MaxSize)
		if err != nil {
			return fmt.Errorf("accumulator append fifo: %w", err)
		}
		if len(evicted) > 0 && a.config.OnEvict != nil {
			a.config.OnEvict(ctx, evicted)
		}
	} else {
		if err := a.store.Append(ctx, value); err != nil {
			return fmt.Errorf("accumulator append: %w", err)
		}
	}

	// Check triggers and flush if needed
	return a.checkAndFlushLocked(ctx)
}

// Flush returns every value and, when OnFlush is set, delivers them to it. This bypasses trigger checks and rate
// limiting. The caller owns the returned values, also when OnFlush fails.
func (a *Accumulator[V]) Flush(ctx context.Context) ([]V, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return nil, ErrAccumulatorClosed
	}

	values, err := a.drainLocked(ctx)
	if err != nil {
		return nil, fmt.Errorf("accumulator flush: %w", err)
	}

	if len(values) > 0 && a.config.OnFlush != nil {
		if err := a.config.OnFlush(ctx, values); err != nil {
			return values, fmt.Errorf("accumulator flush handler: %w", err)
		}
	}

	return values, nil
}

// drainLocked removes every value, retained ones first. The caller must hold mu.Lock.
func (a *Accumulator[V]) drainLocked(ctx context.Context) ([]V, error) {
	values, err := a.store.Flush(ctx)
	if err != nil {
		return nil, err
	}
	a.lastFlush = time.Now()
	if held := a.retained.Swap(nil); held != nil {
		values = append(*held, values...)
	}
	return values, nil
}

// deliverLocked hands every value to OnFlush, retaining them when it fails. The caller must hold mu.Lock.
func (a *Accumulator[V]) deliverLocked(ctx context.Context) error {
	values, err := a.drainLocked(ctx)
	if err != nil {
		return err
	}
	if len(values) == 0 {
		return nil
	}
	if err := a.config.OnFlush(ctx, values); err != nil {
		if limit := a.config.MaxSize; limit > 0 && len(values) > limit {
			if a.config.OnEvict != nil {
				a.config.OnEvict(ctx, values[:len(values)-limit])
			}
			values = values[len(values)-limit:]
		}
		a.retained.Store(&values)
		return fmt.Errorf("%w: %w", ErrFlushFailed, err)
	}
	return nil
}

func (a *Accumulator[V]) held() []V {
	if held := a.retained.Load(); held != nil {
		return *held
	}
	return nil
}

// Size returns the current number of values in the accumulator.
func (a *Accumulator[V]) Size(ctx context.Context) (int, error) {
	size, err := a.store.Size(ctx)
	if err != nil {
		return 0, err
	}
	return size + len(a.held()), nil
}

// Measure returns the current measurement of accumulated values using the configured Measurer.
func (a *Accumulator[V]) Measure(ctx context.Context) (int, error) {
	values, err := a.store.Get(ctx)
	if err != nil {
		return 0, fmt.Errorf("accumulator measure: %w", err)
	}
	if held := a.held(); len(held) > 0 {
		values = append(slices.Clone(held), values...)
	}
	return a.measurer.Measure(ctx, values), nil
}

// IsExpired returns true if the accumulator has expired based on TTL and KeepAlive settings.
func (a *Accumulator[V]) IsExpired(ctx context.Context) bool {
	if a.config.TTL == 0 {
		return false // Never expires
	}

	// If KeepAlive is false, use absolute TTL from creation
	if !a.config.KeepAlive {
		return time.Since(a.created) > a.config.TTL
	}

	// KeepAlive enabled - check last activity
	lastActivity, err := a.store.LastActivity(ctx)
	if err != nil {
		if a.config.OnError != nil {
			a.config.OnError(err)
		}
		return false
	}

	if lastActivity.IsZero() {
		// Never active - use creation time
		return time.Since(a.created) > a.config.TTL
	}

	return time.Since(lastActivity) > a.config.TTL
}

// Touch updates the last activity time. Only useful when KeepAlive is enabled.
func (a *Accumulator[V]) Touch(ctx context.Context) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return ErrAccumulatorClosed
	}
	return a.store.Touch(ctx)
}

// Close delivers the remaining values to OnFlush, if set, and releases the store. When delivery fails it returns
// ErrFlushFailed and stays open, so the values can be flushed or the close retried. Closing again after success returns
// the store's close error.
func (a *Accumulator[V]) Close(ctx context.Context) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return a.closeErr
	}
	if a.config.OnFlush != nil {
		if err := a.deliverLocked(ctx); err != nil {
			return err
		}
	}
	return a.releaseLocked()
}

// discard releases the store without delivering the remaining values.
func (a *Accumulator[V]) discard() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return a.closeErr
	}
	return a.releaseLocked()
}

func (a *Accumulator[V]) releaseLocked() error {
	a.closed = true
	a.retained.Store(nil)
	a.closeErr = a.store.Close()
	return a.closeErr
}

// expire delivers and closes the accumulator if it is still expired; a delivery failure keeps it for a later attempt.
func (a *Accumulator[V]) expire(ctx context.Context) (bool, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed || !a.IsExpired(ctx) {
		return false, nil
	}
	if a.config.OnFlush != nil {
		if err := a.deliverLocked(ctx); err != nil {
			return false, err
		}
	}
	return true, a.releaseLocked()
}

// checkAndFlushLocked delivers to OnFlush when retained values or the triggers ask for it, respecting MinInterval.
// Without OnFlush nothing is removed automatically. The caller must hold mu.Lock.
func (a *Accumulator[V]) checkAndFlushLocked(ctx context.Context) error {
	if a.config.OnFlush == nil {
		return nil
	}
	// Check rate limiting
	if a.config.MinInterval > 0 && !a.lastFlush.IsZero() {
		if time.Since(a.lastFlush) < a.config.MinInterval {
			return nil // Too soon
		}
	}

	if len(a.held()) == 0 {
		// Check if minimum size requirement met
		if a.config.MinSize > 0 {
			values, err := a.store.Get(ctx)
			if err != nil {
				return fmt.Errorf("accumulator check flush get: %w", err)
			}
			if a.measurer.Measure(ctx, values) < a.config.MinSize {
				return nil // Not enough yet
			}
		}
		if !a.evaluateTriggers(ctx) {
			return nil
		}
	}

	if err := a.deliverLocked(ctx); err != nil {
		return fmt.Errorf("accumulator auto-flush: %w", err)
	}
	return nil
}

// evaluateTriggers evaluates all triggers according to TriggerMode. Caller must hold mu.Lock.
func (a *Accumulator[V]) evaluateTriggers(ctx context.Context) bool {
	if len(a.config.Triggers) == 0 {
		return false
	}

	if a.config.TriggerMode == TriggerAll {
		// ALL triggers must fire (AND logic)
		for _, trigger := range a.config.Triggers {
			if !trigger.ShouldFlush(ctx, a) {
				return false
			}
		}
		return true
	}

	// ANY trigger fires (OR logic) - default
	for _, trigger := range a.config.Triggers {
		if trigger.ShouldFlush(ctx, a) {
			return true
		}
	}
	return false
}
