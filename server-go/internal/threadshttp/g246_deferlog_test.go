package threadshttp

import (
	"bytes"
	"errors"
	"log"
	"strings"
	"testing"
)

// TestG246DeferLogOnce: without the trace, a thread's reason for handing a
// GET back to Node is logged once; other reasons and threads get their own
// line, and errors that are not deferrals none.
func TestG246DeferLogOnce(t *testing.T) {
	var buf bytes.Buffer
	prevOut, prevFlags := log.Writer(), log.Flags()
	log.SetOutput(&buf)
	log.SetFlags(0)
	t.Cleanup(func() { log.SetOutput(prevOut); log.SetFlags(prevFlags) })
	prevTrace := deferTrace
	deferTrace = false
	deferSeenMu.Lock()
	deferSeen = map[string]bool{}
	deferSeenMu.Unlock()
	t.Cleanup(func() {
		deferTrace = prevTrace
		deferSeenMu.Lock()
		deferSeen = map[string]bool{}
		deferSeenMu.Unlock()
	})

	logDefer("t1", deferWhy("image parts"))
	logDefer("t1", deferWhy("image parts"))
	logDefer("t1", deferWhy("parent cycle"))
	logDefer("t2", deferWhy("image parts"))
	logDefer("t2", errDefer)
	logDefer("t3", errors.New("disk I/O error"))
	logDefer("t3", nil)

	got := strings.Split(strings.TrimSpace(buf.String()), "\n")
	want := []string{
		"[threads-http] thread t1: GET defers to Node (image parts)",
		"[threads-http] thread t1: GET defers to Node (parent cycle)",
		"[threads-http] thread t2: GET defers to Node (image parts)",
		"[threads-http] thread t2: GET defers to Node (unnamed)",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("log:\n%s\nwant:\n%s", buf.String(), strings.Join(want, "\n"))
	}

	// The trace logs every deferral.
	buf.Reset()
	deferTrace = true
	logDefer("t1", deferWhy("image parts"))
	if !strings.Contains(buf.String(), "t1: GET defers to Node (image parts)") {
		t.Fatalf("trace log: %q", buf.String())
	}

	// Past deferSeenMax pairs nothing more is logged without the trace.
	deferTrace = false
	deferSeenMu.Lock()
	for i := len(deferSeen); i < deferSeenMax; i++ {
		deferSeen[strings.Repeat("x", i+1)] = true
	}
	deferSeenMu.Unlock()
	buf.Reset()
	logDefer("t9", deferWhy("image parts"))
	if buf.Len() != 0 {
		t.Fatalf("logged past the cap: %q", buf.String())
	}
}
