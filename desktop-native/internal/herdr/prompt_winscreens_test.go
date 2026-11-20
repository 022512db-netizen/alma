package herdr

import (
	"os"
	"strings"
	"testing"
)

// Screens hc 0.1.16 read on Windows 11 (pane.read, as text and with its
// colors), with Claude Code 2.1.281 and Codex 0.161.0 waiting on a choice:
// Chat offers the choices from them (X: Suxinnai_).
func TestParsePromptWindowsScreens(t *testing.T) {
	for _, c := range []struct {
		file  string
		first string
		n     int
	}{
		{"claude-ask.ansi", "Red", 4},
		{"claude-ask.text", "Red", 4},
		{"claude-bash.ansi", "Yes", 4},
		{"claude-bash.text", "Yes", 4},
		{"codex-approve.ansi", "Yes, proceed (y)", 3},
		{"codex-approve.text", "Yes, proceed (y)", 3},
	} {
		b, err := os.ReadFile("testdata/windows-screens/" + c.file)
		if err != nil {
			t.Fatal(err)
		}
		screen := string(b)
		if !ScreenDialog(screen) {
			t.Errorf("%s: not read as a dialog", c.file)
		}
		p := ParsePrompt(PromptStripAnsi(screen))
		if p == nil {
			t.Fatalf("%s: no prompt", c.file)
		}
		if len(p.Options) != c.n || !strings.HasPrefix(p.Options[0].Label, c.first) || p.Options[0].Number != "1" {
			t.Errorf("%s: options %+v, want %d from %q", c.file, p.Options, c.n, c.first)
		}
	}
}
