package sidecar

import (
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestFa6ParseShellPath(t *testing.T) {
	out := "motd\x1b[0m" + fa6EnvMark + "HOME=/h\nPATH=\x1b[1m/opt/homebrew/bin:/usr/bin\nX=1\n" + fa6EnvMark + "bye"
	if got := fa6ParseShellPath(out); got != "/opt/homebrew/bin:/usr/bin" {
		t.Errorf("got %q", got)
	}
	if got := fa6ParseShellPath("PATH=/x"); got != "" {
		t.Errorf("no marks: %q", got)
	}
}

func TestFa6MergePath(t *testing.T) {
	sep := string(os.PathListSeparator)
	got := fa6MergePath(strings.Join([]string{"/a", "/b"}, sep), strings.Join([]string{"/rt", "/b", "", "/c"}, sep))
	if want := strings.Join([]string{"/a", "/b", "/rt", "/c"}, sep); got != want {
		t.Errorf("got %q want %q", got, want)
	}
}

// A login shell whose profile adds a directory: it reaches PATH.
func TestFa6ShellPathProfile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("posix shells")
	}
	if _, err := os.Stat("/bin/bash"); err != nil {
		t.Skip("no bash")
	}
	home := t.TempDir()
	if err := os.WriteFile(home+"/.bash_profile", []byte("echo noise\nexport PATH=/fa6/login/bin:$PATH\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("SHELL", "/bin/bash")
	got := fa6ShellPath(10 * time.Second)
	if !strings.HasPrefix(got, "/fa6/login/bin:") {
		t.Errorf("PATH %q", got)
	}
}

// A login shell that outlasts the wait reports it timed out, so the fix
// tries once more with a longer one (T3Code #35033).
func TestFa6ShellPathTimeout(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("posix shells")
	}
	if _, err := os.Stat("/bin/bash"); err != nil {
		t.Skip("no bash")
	}
	home := t.TempDir()
	if err := os.WriteFile(home+"/.bash_profile", []byte("sleep 2\nexport PATH=/fa6/slow/bin:$PATH\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("SHELL", "/bin/bash")
	if got := fa6ShellPath(300 * time.Millisecond); got != "" || !fa6TimedOut.Load() {
		t.Fatalf("PATH %q, timed out %v", got, fa6TimedOut.Load())
	}
	if got := fa6ShellPath(10 * time.Second); !strings.HasPrefix(got, "/fa6/slow/bin:") || fa6TimedOut.Load() {
		t.Fatalf("longer wait: PATH %q, timed out %v", got, fa6TimedOut.Load())
	}
}
