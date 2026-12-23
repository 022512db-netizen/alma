package gitargs

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestIndex(t *testing.T) {
	want := "status --porcelain"
	if runtime.GOOS == "darwin" {
		want = "-c core.preloadIndex=false " + want
	}
	if got := strings.Join(Index(t.TempDir(), "status", "--porcelain"), " "); got != want {
		t.Errorf("on this disk: %s, want %s", got, want)
	}
	// A folder nothing is known about: git as it is.
	if got := strings.Join(Index(filepath.Join(t.TempDir(), "gone"), "status"), " "); got != "status" {
		t.Errorf("a folder that is gone: %s", got)
	}
}
