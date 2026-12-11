package acpsession

import (
	"os"
	"path/filepath"
	"testing"
)

// TestG357AutoCompactWindow: claudeCodeAutoCompactWindow — the variable in
// the environment, then in settings env, then modelSettings by the id
// trimmed, lowercased and without [1m], then the top-level value; "auto"
// is no window.
func TestG357AutoCompactWindow(t *testing.T) {
	settings := func(body string) string {
		dir := t.TempDir()
		if body != "" {
			if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return dir
	}
	home := t.TempDir() // no .claude in it
	for _, c := range []struct {
		name, body, env, model string
		want                   int
		ok, sure               bool
	}{
		{"env", ``, "500_000", "opus", 500000, true, true},
		{"env over settings", `{"autoCompactWindow":300000}`, " 400000 ", "opus", 400000, true, true},
		{"settings env", `{"env":{"CLAUDE_CODE_AUTO_COMPACT_WINDOW":"450000"},"autoCompactWindow":300000}`, "", "opus", 450000, true, true},
		{"per model", `{"modelSettings":{"opus":{"autoCompactWindow":600000}},"autoCompactWindow":300000}`, "", " Opus[1m] ", 600000, true, true},
		{"top level", `{"modelSettings":{"sonnet":{"autoCompactWindow":600000}},"autoCompactWindow":300000}`, "", "opus", 300000, true, true},
		{"auto", `{"autoCompactWindow":"auto"}`, "", "opus", 0, false, true},
		{"too small", `{"autoCompactWindow":999}`, "abc", "opus", 0, false, true},
		{"not an object", `[1]`, "", "opus", 0, false, true},
		{"dotted capital I", `{"modelSettings":{"` + string([]rune{'i', 0x307}) + `x":{"autoCompactWindow":700000}}}`, "", string(rune(0x130)) + "X", 700000, true, true},
		{"sigma", `{"autoCompactWindow":300000}`, "", "a" + string(rune(0x3A3)), 0, false, false},
	} {
		dir := settings(c.body)
		getenv := func(k string) string {
			switch k {
			case "CLAUDE_CONFIG_DIR":
				return " " + dir + " "
			case "CLAUDE_CODE_AUTO_COMPACT_WINDOW":
				return c.env
			}
			return ""
		}
		w, ok, sure := ClaudeCodeAutoCompactWindow(c.model, getenv, home)
		if w != c.want || ok != c.ok || sure != c.sure {
			t.Errorf("%s: %d %v %v, want %d %v %v", c.name, w, ok, sure, c.want, c.ok, c.sure)
		}
	}
	// No CLAUDE_CONFIG_DIR: ~/.claude/settings.json under the given home.
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".claude", "settings.json"), []byte(`{"autoCompactWindow":250000}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if w, ok, _ := ClaudeCodeAutoCompactWindow("opus", func(string) string { return "" }, home); !ok || w != 250000 {
		t.Fatalf("home: %d %v", w, ok)
	}
	// The env block still reads through the shared cache.
	dir := settings(`{"env":{"CLAUDE_CODE_MAX_CONTEXT_TOKENS":"265000"}}`)
	if w, ok := ClaudeCodeConfiguredContextWindow(func(k string) (string, bool) {
		if k == "CLAUDE_CONFIG_DIR" {
			return dir, true
		}
		return "", false
	}, home); !ok || w != 265000 {
		t.Fatalf("configured: %d %v", w, ok)
	}
}
