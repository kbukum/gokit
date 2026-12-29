# stream

Pull-based data pipeline with composable operators, plus a bounded push fan-out source.

`stream` provides lazy, backpressure-aware data processing for Go. Pipelines pull values on demand — no work happens until you call `Collect`, `Drain`, or `ForEach`. This design naturally handles flow control without buffering or blocking. For the genuinely push-shaped "one source, many observers" case, `Broadcaster` fans events out to independent subscribers with bounded, drop-on-overflow buffers.

gokit provides a stream operator vocabulary (`map`/`filter`/`fan_out`/`window`/`batch`/`parallel`/`merge`/`partition`/…) and a `Broadcaster`, expressed idiomatically in Go: a pull iterator for transformation pipelines and a bounded channel bus for fan-out. No operator buffers without bound.

## Features

- **Lazy evaluation** — operators compose but don't execute until pulled
- **Backpressure** — upstream producers only generate values when downstream consumers request them
- **Composable operators** — map, filter, batch, throttle, window, and more
- **Provider integration** — structurally compatible with `provider.Iterator[T]`
- **Context-aware** — all operations support cancellation and deadlines
- **Type-safe** — full generic support for strongly typed pipelines

## Install

```bash
go get github.com/kbukum/gokit@latest
```

Pipeline is part of the core module — no separate sub-module import needed.

## Quick Start

```go
package main

import (
    "context"
    "fmt"
    "github.com/kbukum/gokit/stream"
)

func main() {
    ctx := context.Background()

    // Create a pipeline from a slice
    src := stream.FromSlice([]int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10})

    // Double each value
    doubled := stream.Map(src, func(_ context.Context, n int) (int, error) {
        return n * 2, nil
    })

    // Keep only even numbers
    evens := stream.Filter(doubled, func(n int) bool {
        return n%2 == 0
    })

    // Collect results
    results, err := stream.Collect(ctx, evens)
    if err != nil {
        panic(err)
    }

    fmt.Println(results) // [2, 4, 6, 8, 10, 12, 14, 16, 18, 20]
}
```

## Operators

### Operator reference

| Canonical operator | gokit symbol | Notes |
| --- | --- | --- |
| `map` | `stream.Map` | Lazy, ordered one-to-one transform. |
| `filter` | `stream.Filter` | Pulls until a value matches the predicate. |
| `batch` | `stream.Batch` | Emits by size or timeout. |
| `window` | `stream.TumblingWindow` | Fixed-duration non-overlapping windows. |
| `sliding` | `stream.SlidingWindow` | Time-based overlapping windows. |
| `fan_out` | `stream.FanOut` | Runs multiple functions for each input and emits `[]O`. |
| `parallel` | `stream.Parallel` | Concurrent map; output order is not preserved. |
| `merge` | `stream.Merge` | Concurrently merges multiple pipelines. |
| `partition` | `stream.Partition` | Streaming bounded tee into matching/rejected branches. |
| `throttle` | `stream.Throttle` | Drops values that arrive before the interval elapses. |
| `debounce` | `stream.Debounce` | Emits the latest value after a quiet period. |
| `debounce_batch` | `stream.DebounceBatch` | Accumulates every value in a burst and emits the window after a quiet period or once a size cap is hit. |
| `distinct` | `stream.Distinct` | Removes duplicate comparable values. |
| `take` | `stream.Take` | Emits at most the first `n` values. |
| `skip` | `stream.Skip` | Ignores the first `n` values. |
| `buffer` | `stream.Buffer` | Bounded channel between stages; size <= 0 becomes 1. |
| `broadcaster` | `stream.Broadcaster` | Bounded push fan-out to many subscribers; drops overflow per subscriber, observable via `DroppedCount`/`OnDrop`. |

### Synchronous Operators

| Operator | Description |
| ---------- | ------------- |
| `Map[I, O](p *Pipeline[I], fn func(context.Context, I) (O, error)) *Pipeline[O]` | Transform each value |
| `FlatMap[I, O](p *Pipeline[I], fn func(context.Context, I) (Iterator[O], error)) *Pipeline[O]` | Transform each value into multiple values |
| `Filter[T](p *Pipeline[T], fn func(T) bool) *Pipeline[T]` | Keep values matching predicate |
| `Tap[T](p *Pipeline[T], fn func(context.Context, T) error) *Pipeline[T]` | Side-effect without altering value (logging, metrics) |
| `TapEach[T](p *Pipeline[[]T], fns ...func(context.Context, T) error) *Pipeline[[]T]` | Per-element side-effect on slices |
| `FanOut[I, O](p *Pipeline[I], fns ...func(context.Context, I) (O, error)) *Pipeline[[]O]` | Apply multiple functions in parallel, collect as slice |
| `Reduce[T, R](p *Pipeline[T], init R, fn func(R, T) R) *Pipeline[R]` | Accumulate all values into one result |
| `Concat[T](pipelines ...*Pipeline[T]) *Pipeline[T]` | Join pipelines sequentially |

### Concurrent Operators

The first failure, including cancellation of the context that created the iterator, is returned after the values produced before it; a canceled stream never looks complete. `Close` waits for upstream `Next` calls to return before closing sources, so sources and worker functions must honor their context. Time-aware operators return a partial batch or window before a failure.

| Operator | Description |
| ---------- | ------------- |
| `Buffer[T](p *Pipeline[T], size int) *Pipeline[T]` | Decouple producer/consumer with buffered channel |
| `Parallel[I, O](p *Pipeline[I], n int, fn func(context.Context, I) (O, error)) *Pipeline[O]` | Concurrent Map with worker pool (order NOT preserved) |
| `Merge[T](pipelines ...*Pipeline[T]) *Pipeline[T]` | Combine pipelines concurrently (order NOT preserved) |

### Push Fan-Out (Broadcaster)

For the "watch one source → fan a typed change stream out to many independent observers" shape (config reloads, service discovery, cache invalidation, secret rotation), use `Broadcaster[T]`. Each subscriber owns a private bounded channel: a subscriber lagging beyond its buffer drops the overflow (backpressure by drop) but never blocks the broadcaster or its peers. Dropped overflow is observable — without changing drop semantics — via `DroppedCount()` and an optional `WithBroadcastOnDrop` hook that a consumer can bridge to a metric.

| Operator | Description |
| ---------- | ------------- |
| `NewBroadcaster[T](opts ...BroadcasterOption) *Broadcaster[T]` | Create a fan-out bus (default buffer `DefaultBroadcastBuffer` = 64) |
| `WithBroadcastBuffer(size int) BroadcasterOption` | Set per-subscriber buffer (clamped to >= 1) |
| `WithBroadcastOnDrop(hook func()) BroadcasterOption` | Observe each dropped event (hook runs under the lock; keep it cheap, e.g. bridge to a counter) |
| `(*Broadcaster[T]).Subscribe(ctx) <-chan T` | Register a subscriber; channel closes on ctx cancel or `Close` |
| `(*Broadcaster[T]).Broadcast(item T)` | Deliver to all live subscribers; full subscribers drop the event |
| `(*Broadcaster[T]).Close()` | Terminate all subscribers and release their goroutines (idempotent) |
| `(*Broadcaster[T]).SubscriberCount() int` / `Buffer() int` | Live subscriber count / per-subscriber buffer |
| `(*Broadcaster[T]).DroppedCount() uint64` | Total events dropped because a subscriber's buffer was full |

A runnable end-to-end consumer lives in [`examples/broadcast-demo`](../examples/broadcast-demo/): it fans config-change events to several subscribers, overruns a deliberately-slow one, and bridges `WithBroadcastOnDrop` to an `observability` counter.

```go
b := stream.NewBroadcaster[Config](stream.WithBroadcastBuffer(16))
defer b.Close()

ctx, cancel := context.WithCancel(context.Background())
defer cancel()
updates := b.Subscribe(ctx)
go func() {
    for cfg := range updates { // ends when ctx is canceled or b.Close() is called
        reload(cfg)
    }
}()

b.Broadcast(newConfig) // reaches every live subscriber; slow ones drop overflow
```

### Stream/Time-Aware Operators

| Operator | Description |
| ---------- | ------------- |
| `Throttle[T](p *Pipeline[T], interval time.Duration) *Pipeline[T]` | Rate-limit values (drop values arriving faster than interval) |
| `Batch[T](p *Pipeline[T], size int, timeout time.Duration) *Pipeline[[]T]` | Collect N items or wait timeout, emit as slice |
| `Debounce[T](p *Pipeline[T], duration time.Duration) *Pipeline[T]` | Wait for silence before emitting latest value |
| `DebounceBatch[T](p *Pipeline[T], quiet time.Duration, maxItems int) *Pipeline[[]T]` | Accumulate a burst (trailing-edge) and emit the window after a quiet gap or at a size cap |
| `TumblingWindow[T](p *Pipeline[T], duration time.Duration) *Pipeline[[]T]` | Non-overlapping fixed-duration windows |
| `SlidingWindow[T](p *Pipeline[T], timeFn func(T) time.Time, windowSize, slideBy time.Duration) *Pipeline[[]T]` | Overlapping event-time windows with configurable slide |

### Terminal Operators

| Operator | Description |
| ---------- | ------------- |
| `Collect[T](ctx context.Context, p *Pipeline[T]) ([]T, error)` | Pull all values into a slice |
| `Drain[T](p *Pipeline[T], sink func(context.Context, T) error) *Runnable` | Pull values and pass to a sink, discard results |
| `ForEach[T](ctx context.Context, p *Pipeline[T], fn func(context.Context, T) error) error` | Apply function to each value |

### Source Constructors

| Constructor | Description |
| ------------- | ------------- |
| `FromSlice[T](items []T) *Pipeline[T]` | Create pipeline from slice |
| `From[T](iter Iterator[T]) *Pipeline[T]` | Create pipeline from any iterator (including `provider.Iterator[T]`) |
| `FromFunc[T](fn func(context.Context) Iterator[T]) *Pipeline[T]` | Create pipeline from an iterator-producing function |

## Usage Examples

### Example 1: Data Transformation

```go
ctx := context.Background()

// Process a list of user IDs
userIDs := stream.FromSlice([]string{"u1", "u2", "u3", "u4", "u5"})

// Fetch user data
users := stream.Map(userIDs, func(ctx context.Context, id string) (*User, error) {
    return userService.GetByID(ctx, id)
})

// Filter active users
active := stream.Filter(users, func(u *User) bool {
    return u.Active
})

// Collect results
activeUsers, err := stream.Collect(ctx, active)
```

### Example 2: Batching & Throttling

```go
// Stream of events
events := stream.From(eventSource) // eventSource implements Iterator[Event]

// Rate-limit to 10 events/sec
throttled := stream.Throttle(events, 100*time.Millisecond)

// Batch into groups of 50 or every 5 seconds
batched := stream.Batch(throttled, 50, 5*time.Second)

// Process each batch
stream.Drain(batched, func(ctx context.Context, batch []Event) error {
    return batchProcessor.Process(ctx, batch)
}).Run(ctx)
```

### Example 3: Provider Integration

```go
import (
    "github.com/kbukum/gokit/stream"
    "github.com/kbukum/gokit/provider"
)

// Assume audioSource implements provider.Iterator[AudioChunk]
src := stream.From(audioSource)

// Transcribe audio chunks
transcribed := stream.FlatMap(src, func(ctx context.Context, chunk AudioChunk) (Iterator[Segment], error) {
    return transcriber.Execute(ctx, chunk)
})

// Publish to Kafka as side-effect
tapped := stream.Tap(transcribed, func(ctx context.Context, seg Segment) error {
    return kafkaPublisher.Send(ctx, seg)
})

// Identify speakers
identified := stream.Map(tapped, func(ctx context.Context, seg Segment) (IdentifiedSegment, error) {
    return speakerID.Execute(ctx, seg)
})

// Drain to final sink
stream.Drain(identified, finalSink.Send).Run(ctx)
```

### Example 4: Windowing

```go
// Stream of metrics
metrics := stream.From(metricSource) // metricSource implements Iterator[Metric]

// Create 1-minute tumbling windows
windows := stream.TumblingWindow(metrics, 1*time.Minute)

// Aggregate each window
aggregated := stream.Map(windows, func(ctx context.Context, window []Metric) (Summary, error) {
    return aggregator.Summarize(window), nil
})

// Store summaries
stream.Drain(aggregated, summaryStore.Save).Run(ctx)
```

### Example 5: FanOut (Parallel Processing)

```go
// Process data through multiple models concurrently
src := stream.FromSlice(audioChunks)

results := stream.FanOut(src,
    modelA.Execute, // Run in parallel
    modelB.Execute,
    modelC.Execute,
)

// Each value is now []Result containing outputs from all 3 models
stream.Drain(results, func(ctx context.Context, outputs []Result) error {
    return combiner.Merge(ctx, outputs)
}).Run(ctx)
```

### Example 6: Error Handling

```go
src := stream.FromSlice(items)

processed := stream.Map(src, func(ctx context.Context, item Item) (Result, error) {
    // Errors propagate and halt the pipeline
    if err := validate(item); err != nil {
        return Result{}, fmt.Errorf("validation failed: %w", err)
    }
    return process(item), nil
})

// Collect will return the first error encountered
results, err := stream.Collect(ctx, processed)
if err != nil {
    log.Error("pipeline failed", map[string]interface{}{"error": err})
    return
}
```

### Example 7: Parallel Processing with Workers

```go
// Process 100 items with 10 concurrent workers
src := stream.FromSlice(items)

// Order is NOT preserved with Parallel
processed := stream.Parallel(src, 10, func(ctx context.Context, item Item) (Result, error) {
    return heavyProcessing(ctx, item)
})

results, err := stream.Collect(ctx, processed)
```

## Design Philosophy

### Pull vs Push

**Pull-based** (this library):

- Downstream pulls from upstream
- Natural backpressure — producer only works when consumer is ready
- No buffering required
- Lazy evaluation — nothing happens until terminal operator runs

**Push-based** (channels, reactive streams):

- Upstream pushes to downstream
- Requires explicit backpressure mechanism
- Buffering often needed
- Eager evaluation — producers start immediately

### Structural Compatibility with Provider

The `Iterator[T]` interface is structurally identical to `provider.Iterator[T]`:

```go
type Iterator[T any] interface {
    Next(ctx context.Context) (T, bool, error)
    Close() error
}
```

This means provider streams plug directly into pipelines:

```go
// Provider iterator
audioIterator := audioProvider.Stream(ctx, input)

// Wrap in pipeline
p := stream.From(audioIterator)

// Apply operators
transcribed := stream.FlatMap(p, transcriber.Execute)
```

## Testing

Use `FromSlice` for deterministic test data:

```go
func TestPipeline(t *testing.T) {
    ctx := context.Background()
    src := stream.FromSlice([]int{1, 2, 3})

    doubled := stream.Map(src, func(_ context.Context, n int) (int, error) {
        return n * 2, nil
    })

    result, err := stream.Collect(ctx, doubled)
    require.NoError(t, err)
    assert.Equal(t, []int{2, 4, 6}, result)
}
```

## Performance Considerations

- **Lazy evaluation** means no work until terminal operator runs
- **Synchronous operators** (Map, Filter) add negligible overhead
- **Concurrent operators** (Parallel, Buffer, Merge) spawn goroutines — use when I/O or CPU-heavy work benefits from parallelism
- **Throttle/Batch/Debounce** use timers — appropriate for real-time/streaming scenarios, not batch processing
- **Context cancellation** stops the pipeline immediately at the next operator

## Related Packages

- **provider** — Provider pattern with Iterator interface (structurally compatible)
- **dag** — Dependency-ordered task orchestration with batch/stream modes
- **sse** — Server-sent events broadcasting (push-based, not pull-based)

## License

[MIT](../LICENSE) — Copyright (c) 2024 kbukum
