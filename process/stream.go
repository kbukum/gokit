package process

import (
	"context"
	stderrors "errors"
	"fmt"
	"io"
	"os/exec"
	"sync"
	"time"

	goerrors "github.com/kbukum/gokit/errors"
)

// StreamName identifies a subprocess output stream.
type StreamName string

const (
	// StreamStdout identifies standard output chunks.
	StreamStdout StreamName = "stdout"
	// StreamStderr identifies standard error chunks.
	StreamStderr StreamName = "stderr"
)

// StreamChunk is one chunk of subprocess output.
type StreamChunk struct {
	Stream StreamName
	Data   []byte
}

// Stream executes a subprocess and emits stdout/stderr chunks while it runs. When emit is non-nil,
// Stream invokes it sequentially from an internal goroutine. The callback should return promptly;
// a slow callback applies backpressure to subprocess output after the internal buffer fills, and one
// that stalls past the grace period after exit truncates the output with an error. Cancellation and
// descendant handling match [Run].
func Stream(ctx context.Context, cmd Command, emit func(StreamChunk)) (*Result, error) {
	if cmd.Binary == "" {
		return nil, goerrors.MissingField("binary")
	}

	policy := resolveLifecycle(cmd)

	start := time.Now()
	stdout := newLimitedBuffer(cmd.MaxOutputBytes)
	stderr := newLimitedBuffer(cmd.MaxOutputBytes)

	var emitWG sync.WaitGroup
	var chunks chan StreamChunk
	var outWriter, errWriter io.Writer = stdout, stderr
	if emit != nil {
		chunks = make(chan StreamChunk, 64)
		outWriter = chunkWriter{capture: stdout, stream: StreamStdout, chunks: chunks}
		errWriter = chunkWriter{capture: stderr, stream: StreamStderr, chunks: chunks}
		emitWG.Go(func() {
			for chunk := range chunks {
				emit(chunk)
			}
		})
	}
	finishEmit := func() {
		if chunks != nil {
			close(chunks)
			emitWG.Wait()
		}
	}

	// A fresh command is built on every start attempt: an ETXTBSY retry cannot reuse a
	// Cmd whose Start already failed. exec copies output through the writers, so
	// WaitDelay also bounds output held open by descendants.
	var c *exec.Cmd
	err := startWithETXTBSYRetry(func() error {
		c = exec.CommandContext(ctx, cmd.Binary, cmd.Args...) //nolint:gosec // dynamic args are the purpose of this package
		c.Dir = cmd.Dir
		c.Env = mergeEnv(cmd)
		applyInput(c, cmd)
		c.Stdout, c.Stderr = outWriter, errWriter
		applyLifecycle(c, policy)
		return c.Start()
	})
	if err != nil {
		finishEmit()
		return nil, SpawnError(fmt.Sprintf("process: start %s", cmd.Binary), err)
	}

	waitErr := c.Wait()
	cleanupErr := killLeftovers(c, policy, waitErr)
	finishEmit()

	result := &Result{
		Stdout:          stdout.Bytes(),
		StdoutTruncated: stdout.Truncated(),
		Stderr:          stderr.Bytes(),
		StderrTruncated: stderr.Truncated(),
		ExitCode:        exitCodeOf(c.ProcessState),
		Duration:        time.Since(start),
		Forced:          wasForced(c.ProcessState),
	}

	if waitErr != nil {
		return result, stderrors.Join(classifyRunError(ctx, cmd, result, c.ProcessState != nil, waitErr), cleanupErr)
	}
	return result, nil
}

// chunkWriter captures one output stream and forwards copies of it to the emit goroutine.
type chunkWriter struct {
	capture *limitedBuffer
	stream  StreamName
	chunks  chan<- StreamChunk
}

func (w chunkWriter) Write(p []byte) (int, error) {
	chunk := append([]byte(nil), p...)
	if _, err := w.capture.Write(chunk); err != nil {
		return 0, err
	}
	w.chunks <- StreamChunk{Stream: w.stream, Data: chunk}
	return len(p), nil
}
