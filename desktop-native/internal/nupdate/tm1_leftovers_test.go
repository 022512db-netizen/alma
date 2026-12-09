package nupdate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTm1CleanLeftoversRemovesEarlierUpdatesOnly(t *testing.T) {
	dir := t.TempDir()
	oldRoot := ad1WorkRoot
	ad1WorkRoot = func() (string, error) { return filepath.Join(dir, "none"), nil }
	t.Cleanup(func() { ad1WorkRoot = oldRoot })
	target := filepath.Join(dir, "Alma")
	mk := func(name string, age time.Duration) string {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(p, "alma-next.exe"), []byte("x"), 0o644)
		when := time.Now().Add(-age)
		os.Chtimes(p, when, when)
		return p
	}
	done := mk(".Alma.update-111", time.Hour)
	pkg := mk(".alma-package.update-222", time.Hour)
	fresh := mk(".Alma.update-333", time.Minute)
	staged := mk(".Alma.update-444", time.Hour)
	other := mk("Projects", time.Hour)
	u := &Updater{Config: &Config{Target: target}}
	u.staged = staged
	u.CleanLeftovers()
	for p, want := range map[string]bool{done: false, pkg: false, fresh: true, staged: true, other: true} {
		if _, err := os.Stat(p); (err == nil) != want {
			t.Errorf("%s: kept=%v, want %v", filepath.Base(p), err == nil, want)
		}
	}
}

func TestTm1WindowsHelpersRetryTheRemoval(t *testing.T) {
	for name, s := range map[string]string{"swap": windowsHelper, "nsis": k2NSISHelper} {
		if !containsAll(s, "function Remove-Retry($dir)", "Remove-Retry $work\n") {
			t.Errorf("%s helper doesn't retry removing its folder", name)
		}
	}
}

func containsAll(s string, parts ...string) bool {
	for _, p := range parts {
		if !strings.Contains(s, p) {
			return false
		}
	}
	return true
}

