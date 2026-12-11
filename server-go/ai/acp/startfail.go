package acp

import (
	"errors"
	"io"
	"io/fs"
	"os/exec"
	"strconv"
	"sync"
	"time"
)

// acp-startup-error.ts: an agent that can't be spawned, or that exits before
// it answers initialize, fails its start at once with what happened, and
// what it wrote to stderr meanwhile, instead of a closed connection.

// ExitedError is AcpAgentExitedError: the agent ended before it was ready.
type ExitedError struct {
	Command string
	// Code is the exit code, -1 when a signal ended it.
	Code   int
	Signal string
	// Stderr is what the agent wrote to stderr (its last 64 KB).
	Stderr string
}

func (e *ExitedError) Error() string {
	how := "exit code " + strconv.Itoa(e.Code)
	if e.Code < 0 {
		s := e.Signal
		if s == "" {
			s = "unknown"
		}
		how = "signal " + s
	}
	return `"` + e.Command + `" exited before it was ready (` + how + ")"
}

// SpawnError is AcpAgentSpawnError: the agent could not be started at all.
type SpawnError struct {
	Command string
	Err     error
}

func (e *SpawnError) Error() string {
	why := e.Err.Error()
	var ee *exec.Error
	var pe *fs.PathError
	switch {
	case errors.As(e.Err, &ee) && errors.Is(ee.Err, exec.ErrNotFound):
		why = `"` + ee.Name + `" was not found`
	case errors.As(e.Err, &pe) && errors.Is(pe.Err, fs.ErrNotExist):
		why = `"` + pe.Path + `" was not found`
	}
	return `"` + e.Command + `" could not be started: ` + why + " (" + e.Err.Error() + ")"
}

func (e *SpawnError) Unwrap() error { return e.Err }

const stderrKeep = 64 << 10

// stderrTail passes the agent's stderr on and keeps its last 64 KB.
type stderrTail struct {
	mu  sync.Mutex
	w   io.Writer
	buf []byte
}

func (t *stderrTail) Write(p []byte) (int, error) {
	if t.w != nil {
		_, _ = t.w.Write(p)
	}
	t.mu.Lock()
	t.buf = append(t.buf, p...)
	if n := len(t.buf); n > stderrKeep {
		t.buf = append([]byte(nil), t.buf[n-stderrKeep:]...)
	}
	t.mu.Unlock()
	return len(p), nil
}

func (t *stderrTail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.buf)
}

// startFailure is err as an ExitedError when the agent has ended: at once
// when initialize failed for a closed connection (the process is reaped
// soon after its stdout closes), else only if it already has.
func startFailure(proc *AgentProcess, command string, tail *stderrTail, err error) error {
	if proc == nil || proc.Exited == nil {
		return err
	}
	wait := time.Duration(0)
	if errors.Is(err, ErrConnectionClosed) {
		wait = 2 * time.Second
	}
	select {
	case <-proc.Exited:
	default:
		if wait == 0 {
			return err
		}
		select {
		case <-proc.Exited:
		case <-time.After(wait):
			return err
		}
	}
	e := &ExitedError{Command: command, Code: -1, Stderr: tail.String()}
	if proc.ExitStatus != nil {
		e.Code, e.Signal = proc.ExitStatus()
	}
	return e
}
