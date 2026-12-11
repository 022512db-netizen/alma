package acp

import (
	"context"
	"errors"
	"io"
	"os/exec"
	"strings"
	"testing"
	"time"
)

type g279c2fSink struct{}

func (g279c2fSink) Write(p []byte) (int, error) { return len(p), nil }
func (g279c2fSink) Close() error                { return nil }

// g279c2fSpawn is an agent that writes stderr and exits with code before it
// answers; withExit false leaves its exit unknown (a custom Spawn).
func g279c2fSpawn(stderr string, code int, withExit bool) SpawnFunc {
	return func(_ string, _ []string, _ string, _ []string, w io.Writer) (*AgentProcess, error) {
		_, _ = io.WriteString(w, stderr)
		p := &AgentProcess{Stdout: io.NopCloser(strings.NewReader("")), Stdin: g279c2fSink{}, Kill: func() error { return nil }}
		if withExit {
			done := make(chan struct{})
			close(done)
			p.Exited = done
			p.ExitStatus = func() (int, string) { return code, "" }
		}
		return p, nil
	}
}

func TestG279c2fStartFailure(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	m := NewModel("", "", Settings{Command: "agent-test", Spawn: g279c2fSpawn("boom\nError: bad config\n", 3, true)})
	_, err := m.InitSession(ctx, nil)
	var ex *ExitedError
	if !errors.As(err, &ex) {
		t.Fatalf("want ExitedError, got %v", err)
	}
	if ex.Code != 3 || ex.Stderr != "boom\nError: bad config\n" {
		t.Fatalf("exit: %+v", ex)
	}
	if want := `"agent-test" exited before it was ready (exit code 3)`; ex.Error() != want {
		t.Fatalf("message %q", ex.Error())
	}
	if s := (&ExitedError{Command: "a", Code: -1, Signal: "killed"}).Error(); s != `"a" exited before it was ready (signal killed)` {
		t.Fatalf("signal message %q", s)
	}

	// Its exit unknown: the error is what it was.
	m = NewModel("", "", Settings{Command: "agent-test", Spawn: g279c2fSpawn("", 0, false)})
	if _, err = m.InitSession(ctx, nil); errors.As(err, &ex) || !errors.Is(err, ErrConnectionClosed) {
		t.Fatalf("custom spawn: %v", err)
	}

	m = NewModel("", "", Settings{Command: "agent-test", Spawn: func(string, []string, string, []string, io.Writer) (*AgentProcess, error) {
		return nil, &exec.Error{Name: "agent-test", Err: exec.ErrNotFound}
	}})
	_, err = m.InitSession(ctx, nil)
	var sp *SpawnError
	if !errors.As(err, &sp) {
		t.Fatalf("want SpawnError, got %v", err)
	}
	if !strings.HasPrefix(sp.Error(), `"agent-test" could not be started: "agent-test" was not found (`) {
		t.Fatalf("spawn message %q", sp.Error())
	}
}

func TestG279c2fStderrTail(t *testing.T) {
	var passed strings.Builder
	tail := &stderrTail{w: &passed}
	_, _ = tail.Write([]byte(strings.Repeat("a", stderrKeep)))
	_, _ = tail.Write([]byte("end"))
	if s := tail.String(); len(s) != stderrKeep || !strings.HasSuffix(s, "aend") {
		t.Fatalf("tail: %d", len(s))
	}
	if passed.Len() != stderrKeep+3 {
		t.Fatalf("passed on: %d", passed.Len())
	}
}
