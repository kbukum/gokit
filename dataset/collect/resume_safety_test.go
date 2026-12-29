package collect

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"github.com/kbukum/gokit/dataset/payload"
	"github.com/kbukum/gokit/dataset/record"
	"github.com/kbukum/gokit/dataset/stage"
	"github.com/kbukum/gokit/stream"
)

func TestResumeNeverSkipsUnpublishedItems(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	target := stage.NewSliceTarget[item]("mem")
	run := func(src *rangeSource) error {
		_, err := New(WithSources[item](src), WithTargets[item](target), WithClock[item](newTestClock()),
			WithConfig[item](Config{OutputDir: dir})).Run(context.Background())
		return err
	}
	// Within five items of the ceiling: the rest must still be fetched.
	if err := run(&rangeSource{name: "s", total: 50, failAt: 47}); !errors.Is(err, errRangeFail) {
		t.Fatalf("first run error = %v", err)
	}
	if err := run(&rangeSource{name: "s", total: 50, failAt: -1}); err != nil {
		t.Fatal(err)
	}
	offsets := make([]int, 0, 50)
	for _, it := range target.Records() {
		offsets = append(offsets, it.offset)
	}
	slices.Sort(offsets)
	if len(offsets) != 50 || offsets[0] != 0 || offsets[49] != 49 || len(slices.Compact(offsets)) != 50 {
		t.Fatalf("published offsets = %v, want 0..49 once", offsets)
	}
}

func readNames(t *testing.T, path string) []string {
	t.Helper()
	p, err := record.ReadJSONLines(path, payload.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	records, err := stream.Collect(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(records))
	for _, rec := range records {
		name, _ := rec.Get("name")
		names = append(names, name.(string))
	}
	slices.Sort(names)
	return names
}

func TestFileTargetKeepsEarlierRunsAndForceRebuilds(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "out.jsonl")
	run := func(force bool, sources ...stage.Source[record.Record]) {
		t.Helper()
		_, err := New(
			WithSources(sources...),
			WithTargets[record.Record](record.NewFileTarget("file", path, record.FormatJSONLines)),
			WithClock[record.Record](newTestClock()),
			WithConfig[record.Record](Config{OutputDir: dir, Force: force}),
		).Run(context.Background())
		if err != nil {
			t.Fatal(err)
		}
	}
	a := stage.NewSliceSource("a", recordsOf("a1"))
	b := stage.NewSliceSource("b", recordsOf("b1"))
	run(false, a)
	run(false, a, b)
	if got := readNames(t, path); !slices.Equal(got, []string{"a1", "b1"}) {
		t.Fatalf("after incremental run: %v", got)
	}
	run(true, a, b)
	if got := readNames(t, path); !slices.Equal(got, []string{"a1", "b1"}) {
		t.Fatalf("after forced rebuild: %v", got)
	}
}

// cancelingSource cancels the run once it has been drained.
type cancelingSource struct{ cancel context.CancelFunc }

func (s *cancelingSource) Name() string { return "canceling" }

func (s *cancelingSource) Stream(context.Context) *stream.Pipeline[record.Record] {
	return stream.FromFunc(func(context.Context) stream.Iterator[record.Record] {
		s.cancel()
		return &errIter{}
	})
}

func TestCanceledRunReportsCancellation(t *testing.T) {
	t.Parallel()
	for range 20 {
		ctx, cancel := context.WithCancel(context.Background())
		c := New(
			WithSources(stage.Source[record.Record](&cancelingSource{cancel: cancel}), stage.NewSliceSource("later", recordsOf("x"))),
			WithClock[record.Record](newTestClock()),
			WithConfig[record.Record](Config{OutputDir: t.TempDir(), Concurrency: 1}),
		)
		_, err := c.Run(ctx)
		cancel()
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Run error = %v, want context.Canceled", err)
		}
	}
}
