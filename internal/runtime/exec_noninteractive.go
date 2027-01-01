package runtime

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"sync"
	"time"
)

// ExecResult contains bounded output from a non-interactive container exec.
type ExecResult struct {
	Stdout     string `json:"stdout"`
	Stderr     string `json:"stderr"`
	ExitCode   int    `json:"exitCode"`
	Truncated  bool   `json:"truncated"`
	TimedOut   bool   `json:"timedOut"`
	DurationMs int64  `json:"durationMs"`
}

type capBuffer struct {
	mu        sync.Mutex
	buf       bytes.Buffer
	limit     int
	truncated bool
}

func (b *capBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.limit <= 0 {
		b.limit = 24 * 1024
	}
	remain := b.limit - b.buf.Len()
	if remain <= 0 {
		b.truncated = true
		return len(p), nil
	}
	if len(p) > remain {
		b.buf.Write(p[:remain])
		b.truncated = true
		return len(p), nil
	}
	b.buf.Write(p)
	return len(p), nil
}

func (b *capBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// ExecContainer runs `podman exec` non-interactively with a hard timeout and
// bounded output capture. argv is passed directly without a shell.
func (s *Service) ExecContainer(ctx context.Context, container string, argv []string, timeout time.Duration, maxBytes int) (ExecResult, error) {
	if s.client == nil {
		return ExecResult{}, errors.New("podman client not initialized")
	}
	if container == "" || len(argv) == 0 {
		return ExecResult{}, errors.New("container and argv are required")
	}
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	if maxBytes <= 0 {
		maxBytes = 24 * 1024
	}
	execCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(execCtx, "podman", append([]string{"exec", container}, argv...)...)
	s.client.SetupCmdEnv(cmd)
	out := &capBuffer{limit: maxBytes}
	errOut := &capBuffer{limit: maxBytes}
	cmd.Stdout = out
	cmd.Stderr = errOut
	cmd.Stdin = nil
	start := time.Now()
	err := cmd.Run()
	res := ExecResult{
		Stdout:     out.String(),
		Stderr:     errOut.String(),
		ExitCode:   0,
		Truncated:  out.truncated || errOut.truncated,
		DurationMs: time.Since(start).Milliseconds(),
	}
	if errors.Is(execCtx.Err(), context.DeadlineExceeded) {
		res.TimedOut = true
		res.ExitCode = 124
		return res, nil
	}
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			res.ExitCode = ee.ExitCode()
			return res, nil
		}
		return res, fmt.Errorf("podman exec failed: %w", err)
	}
	return res, nil
}
