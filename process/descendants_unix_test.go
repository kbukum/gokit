//go:build !windows

package process_test

import (
	"context"
	"errors"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	apperrors "github.com/kbukum/gokit/errors"
	"github.com/kbukum/gokit/process"
)

// The script prints the PID of a background sleep that inherits the output pipes, then runs tail.
func leakScript(tail string) process.Command {
	return process.Command{
		Binary:      "/bin/sh",
		Args:        []string{"-c", "trap '' TERM; sleep 60 & echo $!; " + tail},
		GracePeriod: 200 * time.Millisecond,
	}
}

func requireGone(t *testing.T, output []byte) {
	t.Helper()
	pid, err := strconv.Atoi(strings.TrimSpace(string(output)))
	if err != nil {
		t.Fatalf("descendant pid %q: %v", output, err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
		if time.Now().After(deadline) {
			_ = syscall.Kill(pid, syscall.SIGKILL)
			t.Fatalf("descendant %d still running", pid)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestRunAndStreamKillDescendantsHoldingOutput(t *testing.T) {
	t.Parallel()

	for name, run := range map[string]func(context.Context, process.Command) (*process.Result, error){
		"run": process.Run,
		"stream": func(ctx context.Context, cmd process.Command) (*process.Result, error) {
			return process.Stream(ctx, cmd, func(process.StreamChunk) {})
		},
	} {
		t.Run(name+"/exit", func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			result, err := run(ctx, leakScript("exit 0"))
			if ctx.Err() != nil {
				t.Fatal("call blocked on the descendant holding its output")
			}
			var appErr *apperrors.AppError
			if !errors.Is(err, exec.ErrWaitDelay) || !errors.As(err, &appErr) || appErr.Code != apperrors.ErrCodeInternal {
				t.Fatalf("err = %v, want an internal error wrapping exec.ErrWaitDelay", err)
			}
			requireGone(t, result.Stdout)
		})
		t.Run(name+"/deadline", func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			start := time.Now()
			result, err := run(ctx, leakScript("wait"))
			if time.Since(start) > 30*time.Second {
				t.Fatal("call blocked past its deadline")
			}
			if !result.TimedOut || err == nil {
				t.Fatalf("result = %+v, err = %v, want a timeout", result, err)
			}
			requireGone(t, result.Stdout)
		})
	}
}
