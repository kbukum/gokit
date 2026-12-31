package worker_test

import (
	"context"
	"testing"
	"time"

	"github.com/kbukum/gokit/worker"
)

func supervisedPool(t *testing.T, size, maxRestarts int, handle func(context.Context, string, func(worker.Event[string])) error) *worker.Pool[string, string] {
	t.Helper()
	pool := worker.NewPool(worker.HandlerFunc[string, string](handle), worker.PoolConfig{
		Name: "queue", Size: size, QueueSize: 10,
		Supervisor: &worker.SupervisorConfig{RestartPolicy: worker.RestartOnFailure, MaxRestarts: maxRestarts, BackoffBase: time.Millisecond},
	})
	t.Cleanup(func() { _ = pool.Stop(context.Background()) })
	return pool
}

func await(t *testing.T, handle *worker.TaskHandle[string]) error {
	t.Helper()
	done := make(chan error, 1)
	go func() {
		_, err := handle.Result()
		done <- err
	}()
	select {
	case err := <-done:
		return err
	case <-time.After(10 * time.Second):
		t.Fatal("task never completed")
		return nil
	}
}

func submit(t *testing.T, pool *worker.Pool[string, string], task string) *worker.TaskHandle[string] {
	t.Helper()
	handle, err := pool.Submit(context.Background(), task)
	if err != nil {
		t.Fatalf("submit %q: %v", task, err)
	}
	return handle
}

func TestSupervisedPoolNeverStrandsTasksBehindBusyWorkers(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	pool := supervisedPool(t, 2, 0, func(_ context.Context, task string, _ func(worker.Event[string])) error {
		if task == "slow" {
			<-release
		}
		return nil
	})
	defer close(release)

	submit(t, pool, "slow")
	for _, task := range []string{"a", "b", "c", "d"} {
		if err := await(t, submit(t, pool, task)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSupervisedPoolFailsQueuedTasksOnceNoWorkerIsHealthy(t *testing.T) {
	t.Parallel()
	started := make(chan struct{})
	release := make(chan struct{})
	pool := supervisedPool(t, 1, 1, func(_ context.Context, task string, _ func(worker.Event[string])) error {
		if task == "crash" {
			close(started)
			<-release
			panic("boom")
		}
		return nil
	})

	crash := submit(t, pool, "crash")
	<-started
	queued := submit(t, pool, "queued")
	close(release)

	if err := await(t, crash); err == nil {
		t.Fatal("crashing task succeeded")
	}
	if err := await(t, queued); err == nil {
		t.Fatal("queued task ran on an unhealthy worker")
	}
	if _, err := pool.Submit(context.Background(), "late"); err == nil {
		t.Fatal("submit succeeded without healthy workers")
	}
}
