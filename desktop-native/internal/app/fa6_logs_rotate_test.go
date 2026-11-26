package app

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func fa6SmallLogs(t *testing.T, max int64, keep int) {
	t.Helper()
	oldMax, oldKeep := fa6LogMax, fa6LogKeep
	fa6LogMax, fa6LogKeep = max, keep
	t.Cleanup(func() { fa6LogMax, fa6LogKeep = oldMax, oldKeep })
}

func fa6Read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// A start appends to a log under the size: an update relaunching the app
// several times a day must not push the day's history out.
func TestFa6RotateOnStartOnlyOverSize(t *testing.T) {
	fa6SmallLogs(t, 100, 3)
	path := filepath.Join(t.TempDir(), "native.log")
	os.WriteFile(path, []byte("morning\n"), 0o600)
	for range 5 {
		fa6Rotate(path)
	}
	if got := fa6Read(t, path); got != "morning\n" {
		t.Fatalf("native.log = %q, want the morning's lines kept", got)
	}
	if _, err := os.Stat(path + ".1"); err == nil {
		t.Fatal("a start under the size rotated the log")
	}
	os.WriteFile(path, []byte(strings.Repeat("x", 101)), 0o600)
	fa6Rotate(path)
	if fi, _ := os.Stat(path); fi.Size() != 0 {
		t.Fatalf("native.log over the size kept %d bytes", fi.Size())
	}
	if got := fa6Read(t, path+".1"); len(got) != 101 {
		t.Fatalf("native.log.1 has %d bytes, want 101", len(got))
	}
}

// Rotations keep fa6LogKeep files, newest in .1, and drop the oldest.
func TestFa6RotateKeepsHistory(t *testing.T) {
	fa6SmallLogs(t, 10, 3)
	path := filepath.Join(t.TempDir(), "native.log")
	for i := 1; i <= 5; i++ {
		os.WriteFile(path, []byte("generation-"+strconv.Itoa(i)), 0o600)
		fa6Rotate(path)
	}
	for i, want := range map[int]string{1: "generation-5", 2: "generation-4", 3: "generation-3"} {
		if got := fa6Read(t, path+"."+strconv.Itoa(i)); got != want {
			t.Fatalf("native.log.%d = %q, want %q", i, got, want)
		}
	}
	if _, err := os.Stat(path + ".4"); err == nil {
		t.Fatal("more than fa6LogKeep rotated files are kept")
	}
}

// The server writes to native.log by its own descriptor (Fa6LogOutput) and
// that output counts toward the size; after a rotation its lines still go
// to native.log, not into the rotated file.
func TestFa6LogFileRotatesWithServerOutput(t *testing.T) {
	fa6SmallLogs(t, 64, 3)
	path := filepath.Join(t.TempDir(), "native.log")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	w := &fa6LogFile{path: path, f: f}
	server, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()

	server.WriteString(strings.Repeat("s", 60) + "\n") // the server's output alone fills the file
	w.Write([]byte("native line\n"))                   // so this write rotates first
	server.WriteString("server after\n")

	if got := fa6Read(t, path+".1"); !strings.HasPrefix(got, strings.Repeat("s", 60)) || strings.Contains(got, "native line") {
		t.Fatalf("native.log.1 = %q, want the server's 60 bytes only", got)
	}
	if got := fa6Read(t, path); got != "native line\nserver after\n" {
		t.Fatalf("native.log = %q, want the native line then the server's line", got)
	}
}
