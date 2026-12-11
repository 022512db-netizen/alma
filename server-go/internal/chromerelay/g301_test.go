package chromerelay

import (
	"path/filepath"
	"runtime"
	"testing"
)

// G301: screenshots go under os.tmpdir() as Node names it (TEMP before TMP
// on Windows), not Go's os.TempDir.
func TestG301NodeTmpdir(t *testing.T) {
	a, b := filepath.Join(t.TempDir(), "a"), filepath.Join(t.TempDir(), "b")
	t.Setenv("TMPDIR", "")
	t.Setenv("TMP", a)
	t.Setenv("TEMP", b)
	want := a
	if runtime.GOOS == "windows" {
		want = b
	}
	if got := nodeTmpdir(); got != want {
		t.Fatalf("nodeTmpdir = %q, want %q", got, want)
	}
}
