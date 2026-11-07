package app

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestLcLifecycleLog(t *testing.T) {
	file := filepath.Join(t.TempDir(), "lifecycle.log")
	defer func(p func() string, n func() time.Time) { lcPath, lcNow = p, n }(lcPath, lcNow)
	lcPath = func() string { return file }
	lcNow = func() time.Time { return time.Date(2026, 11, 8, 1, 2, 3, 4_000_000, time.UTC) }
	lc.mu.Lock()
	lc.reason = ""
	lc.mu.Unlock()

	if got := lcQuitReason(); !strings.HasPrefix(got, "unattributed") {
		t.Fatalf("default reason %q", got)
	}
	lcAppend("launch", map[string]any{"platform": lcPlatform()})
	lcNoteQuit("tray-menu", nil)
	lcNoteQuit("update-install", nil) // the first reason wins
	if got := lcQuitReason(); got != "tray-menu" {
		t.Fatalf("reason %q", got)
	}
	lcAppend("before-quit reason="+lcQuitReason(), nil)

	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	pre := `^2026-11-08T01:02:03\.004Z pid=\d+ v=\S* `
	want := []string{
		pre + `launch \{"platform":"\w+"\}$`,
		pre + `quit-requested reason=tray-menu$`,
		pre + `quit-requested reason=update-install$`,
		pre + `before-quit reason=tray-menu$`,
	}
	if len(lines) != len(want) {
		t.Fatalf("lines:\n%s", b)
	}
	for i, re := range want {
		if !regexp.MustCompile(re).MatchString(lines[i]) {
			t.Fatalf("line %d %q !~ %s", i, lines[i], re)
		}
	}

	// Capped, not rotated: a full log takes no more lines.
	if err := os.WriteFile(file, make([]byte, lcLogMax-10), 0o600); err != nil {
		t.Fatal(err)
	}
	lcAppend("will-quit", nil)
	if st, _ := os.Stat(file); st.Size() != lcLogMax-10 {
		t.Fatalf("size %d after the cap", st.Size())
	}
	lc.mu.Lock()
	lc.reason = ""
	lc.mu.Unlock()
}
