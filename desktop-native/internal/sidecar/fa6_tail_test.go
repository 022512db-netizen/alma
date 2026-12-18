package sidecar

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A server that exits before it answers: the error carries what it wrote,
// not only its exit status, and nothing from the log before its spawn
// (Discord: Sloan).
func TestFa6TailExitShowsOutput(t *testing.T) {
	fa6Fake(t)
	logPath := filepath.Join(t.TempDir(), "native.log")
	if err := os.WriteFile(logPath, []byte("an earlier run's line\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(logPath, os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	_, err = StartWith(context.Background(), Options{
		Port:   freePort(t),
		Output: f,
		Env:    []string{"SIDECAR_FAKE_SERVER=1", "SIDECAR_FAKE_FAIL=Error: SQLITE_CORRUPT: database disk image is malformed"},
	})
	if err == nil {
		t.Fatal("the server started")
	}
	msg := err.Error()
	for _, want := range []string{"exited during startup", "exit status 1", "SQLITE_CORRUPT: database disk image is malformed", "[alma-server] starting"} {
		if !strings.Contains(msg, want) {
			t.Errorf("error %q lacks %q", msg, want)
		}
	}
	if strings.Contains(msg, "earlier run") {
		t.Errorf("error %q has the log from before the spawn", msg)
	}
}

func TestFa6LastLines(t *testing.T) {
	in := "\n" + strings.Repeat("x", 300) + "\r\n\n" + "a\nb\nc\nd\ne\nf\ng\n\n"
	got := fa6LastLines(in)
	if got != "b\nc\nd\ne\nf\ng" {
		t.Errorf("got %q", got)
	}
	long := fa6LastLines(strings.Repeat("é", 300))
	if n := len([]rune(long)); n != fa6TailWidth+1 || !strings.HasSuffix(long, "…") {
		t.Errorf("cut to %d runes: %q", n, long)
	}
	if fa6OutputSince("", 0) != "" || fa6OutputSince(filepath.Join(t.TempDir(), "none"), 0) != "" {
		t.Error("output from no file")
	}
}
