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

// PrewarmPath's lookup is the login shell's PATH, taken by whoever starts
// the server; a launch that attaches drops it and its shell is stopped.
func TestFa6PrewarmPath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("posix shells")
	}
	if _, err := os.Stat("/bin/bash"); err != nil {
		t.Skip("no bash")
	}
	home := t.TempDir()
	if err := os.WriteFile(home+"/.bash_profile", []byte("export PATH=/fa6/warm/bin:$PATH\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("SHELL", "/bin/bash")
	t.Setenv("ALMA_FA6_NO_FIXPATH", "")
	PrewarmPath()
	PrewarmPath() // one lookup, however often asked
	j := fa6TakePathJob()
	if j == nil || fa6TakePathJob() != nil {
		t.Fatal("PrewarmPath left no single job")
	}
	<-j.done
	if !strings.HasPrefix(j.path, "/fa6/warm/bin:") {
		t.Fatalf("prewarmed PATH %q", j.path)
	}

	if err := os.WriteFile(home+"/.bash_profile", []byte("sleep 30\nexport PATH=/fa6/late/bin:$PATH\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	PrewarmPath()
	fa6JobMu.Lock()
	j = fa6Job
	fa6JobMu.Unlock()
	start := time.Now()
	fa6DropPathJob()
	select {
	case <-j.done:
	case <-time.After(5 * time.Second):
		t.Fatal("a dropped lookup kept its shell running")
	}
	if j.path != "" || time.Since(start) > 3*time.Second {
		t.Fatalf("dropped lookup: PATH %q after %v", j.path, time.Since(start))
	}
	if fa6TakePathJob() != nil {
		t.Fatal("a dropped lookup is still there to take")
	}
}
