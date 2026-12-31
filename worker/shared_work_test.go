package worker_test

import (
	"context"
	"testing"
	"time"

	"github.com/kbukum/gokit/worker"
)

func TestKeyedWorkOutlivesTheFirstSubmitter(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	started := make(chan struct{})
	pool := worker.NewPool(worker.HandlerFunc[string, string](func(ctx context.Context, _ string, _ func(worker.Event[string])) error {
		close(started)
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}), worker.PoolConfig{Name: "keyed", Size: 1})
	t.Cleanup(func() { _ = pool.Stop(context.Background()) })
	keyed := worker.NewKeyedPool[string](pool)

	first, cancelFirst := context.WithCancel(context.Background())
	handle, _, err := keyed.SubmitOrAttach(first, "k", "task")
	if err != nil {
		t.Fatal(err)
	}
	attached, ok, err := keyed.SubmitOrAttach(context.Background(), "k", "task")
	if err != nil || !ok || attached != handle {
		t.Fatalf("attach = %v, %v", ok, err)
	}
	<-started
	cancelFirst()
	select {
	case <-handle.Done():
		t.Fatal("canceling the first submitter ended the shared work")
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	if err := await(t, attached); err != nil {
		t.Fatalf("shared result = %v", err)
	}
}

func TestPipelineReportsMissingAndMistypedResults(t *testing.T) {
	t.Parallel()
	silent := worker.PipelineStage{Name: "silent", Handler: worker.HandlerFunc[any, any](func(context.Context, any, func(worker.Event[any])) error {
		return nil
	})}
	number := worker.PipelineStage{Name: "number", Handler: worker.HandlerFunc[any, any](func(_ context.Context, _ any, emit func(worker.Event[any])) error {
		emit(resultEvent(1))
		return nil
	})}
	for name, stage := range map[string]worker.PipelineStage{"no result": silent, "wrong type": number} {
		pipe := worker.NewPipeline[string, string]("p", stage)
		if err := pipe.Handle(context.Background(), "in", func(worker.Event[string]) {}); err == nil {
			t.Errorf("%s: pipeline reported success", name)
		}
	}
}
