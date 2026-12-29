package stream

import (
	"context"
	"errors"
	"reflect"
	"sync/atomic"
	"testing"
	"time"
)

// blockingSource emits its values, then blocks in Next until ctx ends and the test releases it, and reports whether
// Close ran while Next was still running. A canceled source ends without an error, the case that could look like
// success.
type blockingSource struct {
	values  chan int
	blocked chan struct{}
	release chan struct{}
	inNext  atomic.Bool
	raced   atomic.Bool
}

func newBlockingSource(values ...int) *blockingSource {
	s := &blockingSource{values: make(chan int, len(values)), blocked: make(chan struct{}, 1), release: make(chan struct{})}
	for _, v := range values {
		s.values <- v
	}
	return s
}

func (s *blockingSource) Next(ctx context.Context) (value int, ok bool, err error) {
	s.inNext.Store(true)
	defer s.inNext.Store(false)
	select {
	case v := <-s.values:
		return v, true, nil
	default:
	}
	select {
	case s.blocked <- struct{}{}:
	default:
	}
	<-ctx.Done()
	<-s.release
	return 0, false, nil
}

func (s *blockingSource) Close() error {
	if s.inNext.Load() {
		s.raced.Store(true)
	}
	return nil
}

func identity(_ context.Context, v int) (int, error) { return v, nil }

// operators adapt every concurrent operator over a source to a stream of values.
var operators = map[string]func(*Pipeline[int]) *Pipeline[int]{
	"buffer":   func(p *Pipeline[int]) *Pipeline[int] { return Buffer(p, 1) },
	"parallel": func(p *Pipeline[int]) *Pipeline[int] { return Parallel(p, 2, identity) },
	"merge":    func(p *Pipeline[int]) *Pipeline[int] { return Merge(p) },
	"debounce": func(p *Pipeline[int]) *Pipeline[int] { return Debounce(p, time.Millisecond) },
	"tumbling": func(p *Pipeline[int]) *Pipeline[int] { return flatten(TumblingWindow(p, time.Millisecond)) },
	"debounce batch": func(p *Pipeline[int]) *Pipeline[int] {
		return flatten(DebounceBatch(p, time.Millisecond, 10))
	},
	"timed batch": func(p *Pipeline[int]) *Pipeline[int] { return flatten(Batch(p, 10, time.Millisecond)) },
	"partition": func(p *Pipeline[int]) *Pipeline[int] {
		matching, rejected := Partition(p, func(int) bool { return true })
		return FromFunc(func(ctx context.Context) Iterator[int] {
			_ = rejected.Iter(ctx).Close()
			return matching.Iter(ctx)
		})
	},
}

func flatten(p *Pipeline[[]int]) *Pipeline[int] {
	return FlatMap(p, func(_ context.Context, batch []int) (Iterator[int], error) {
		return &sliceIter[int]{items: batch}, nil
	})
}

func TestConcurrentOperatorsCloseSourceAfterNextReturns(t *testing.T) {
	t.Parallel()
	for name, operator := range operators {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			source := newBlockingSource(1)
			iter := operator(From[int](source)).Iter(context.Background())
			if _, ok, err := iter.Next(context.Background()); !ok || err != nil {
				t.Fatalf("Next = %v, %v", ok, err)
			}
			<-source.blocked

			closed := make(chan error, 1)
			go func() { closed <- iter.Close() }()
			select {
			case <-closed:
				t.Fatal("Close returned while the source's Next was still running")
			case <-time.After(20 * time.Millisecond):
			}
			close(source.release)
			select {
			case err := <-closed:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("Close did not return")
			}
			if source.raced.Load() {
				t.Fatal("source closed during Next")
			}
		})
	}
}

func TestConcurrentOperatorsReportCancellation(t *testing.T) {
	t.Parallel()
	for name, operator := range operators {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			source := newBlockingSource(1)
			close(source.release)
			ctx, cancel := context.WithCancel(context.Background())
			iter := operator(From[int](source)).Iter(ctx)
			t.Cleanup(func() { _ = iter.Close() })
			if _, ok, err := iter.Next(context.Background()); !ok || err != nil {
				t.Fatalf("Next = %v, %v", ok, err)
			}
			<-source.blocked
			cancel()

			deadline, stop := context.WithTimeout(context.Background(), 10*time.Second)
			defer stop()
			_, ok, err := iter.Next(deadline)
			if ok || !errors.Is(err, context.Canceled) {
				t.Fatalf("Next after cancel = %v, %v, want context.Canceled, not a clean end", ok, err)
			}
		})
	}
}

// failingSource emits its values and then fails once; later calls end cleanly.
type failingSource struct {
	values []int
	err    error
	failed bool
}

func (s *failingSource) Next(context.Context) (value int, ok bool, err error) {
	if len(s.values) > 0 {
		v := s.values[0]
		s.values = s.values[1:]
		return v, true, nil
	}
	if !s.failed {
		s.failed = true
		return 0, false, s.err
	}
	return 0, false, nil
}

func (s *failingSource) Close() error { return nil }

func TestBatchingOperatorsKeepSourceErrors(t *testing.T) {
	t.Parallel()
	failure := errors.New("source failed")
	for name, operator := range map[string]func(*Pipeline[int]) *Pipeline[[]int]{
		"batch":       func(p *Pipeline[int]) *Pipeline[[]int] { return Batch(p, 10, 0) },
		"timed batch": func(p *Pipeline[int]) *Pipeline[[]int] { return Batch(p, 10, time.Hour) },
		"tumbling":    func(p *Pipeline[int]) *Pipeline[[]int] { return TumblingWindow(p, time.Hour) },
		"debounce batch": func(p *Pipeline[int]) *Pipeline[[]int] {
			return DebounceBatch(p, time.Hour, 10)
		},
		"debounce": func(p *Pipeline[int]) *Pipeline[[]int] {
			return Map(Debounce(p, time.Hour), func(_ context.Context, v int) ([]int, error) { return []int{v}, nil })
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, err := Collect(context.Background(), operator(From[int](&failingSource{values: []int{1}, err: failure})))
			if !errors.Is(err, failure) {
				t.Fatalf("Collect error = %v, want the source error", err)
			}
			if !reflect.DeepEqual(got, [][]int{{1}}) {
				t.Fatalf("batches = %v, want the partial batch first", got)
			}
		})
	}
}

func TestBatchFlushesOnTimeoutWhileSourceIsIdle(t *testing.T) {
	t.Parallel()
	source := newBlockingSource(1, 2)
	close(source.release)
	timer := newManualBatchTimer()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	iter := batch(From[int](source), 10, time.Minute, func() batchTimer { return timer }).Iter(ctx)
	defer func() { _ = iter.Close() }()

	go func() {
		<-source.blocked
		timer.fire()
	}()
	got, ok, err := iter.Next(ctx)
	if !ok || err != nil || !reflect.DeepEqual(got, []int{1, 2}) {
		t.Fatalf("Next = %v, %v, %v, want [1 2] once the timeout elapses", got, ok, err)
	}
}

func TestSlidingWindowEmitsTrailingWindows(t *testing.T) {
	t.Parallel()
	base := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	items := []timedValue{{val: 0, ts: base}, {val: 5, ts: base.Add(5 * time.Second)}, {val: 12, ts: base.Add(12 * time.Second)}, {val: 40, ts: base.Add(40 * time.Second)}}
	windowed := SlidingWindow(FromSlice(items), func(v timedValue) time.Time { return v.ts }, 10*time.Second, 5*time.Second)

	windows, err := Collect(context.Background(), windowed)
	if err != nil {
		t.Fatal(err)
	}
	got := make([][]int, 0, len(windows))
	for _, w := range windows {
		got = append(got, extractVals(w))
	}
	want := [][]int{{0, 5}, {5, 12}, {12}, {40}, {40}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("windows = %v, want %v", got, want)
	}
}

func TestSlidingWindowRejectsNonPositiveDurations(t *testing.T) {
	t.Parallel()
	windowed := SlidingWindow(FromSlice([]timedValue{{}}), func(v timedValue) time.Time { return v.ts }, time.Second, 0)
	if _, err := Collect(context.Background(), windowed); err == nil {
		t.Fatal("Collect with a zero slide: want an error")
	}
}
