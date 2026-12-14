package herdr

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// omp 19.4.8's /switch sheet as tmux drew it (capture-pane): 110 columns
// with the cursor on the model in use and on a recent one over the rule,
// 60 columns with the keys cut off before "⎋ close", and a search typed.
func TestParsePromptOmpSwitchCaptured(t *testing.T) {
	all := []string{
		"anthropic/claude-haiku-5-5",
		"openai/gpt-5.6-sol",
		"anthropic/claude-opus-5-5 ✓",
		"anthropic/claude-sonnet-5-5",
		"anthropic/claude-fable-5-2",
		"anthropic/claude-mythos-5-2",
	}
	for _, c := range []struct {
		file   string
		cursor int
		want   []string
	}{
		{"cursor-on-current.txt", 2, all},
		{"cursor-on-recent.txt", 0, all},
		{"narrow.txt", 0, all},
		{"query.txt", 0, []string{
			"anthropic/claude-sonnet-5-5",
			"anthropic/claude-sonnet-5",
			"anthropic/claude-sonnet-4-6",
			"anthropic/claude-sonnet-4-5-20250929",
			"anthropic/claude-sonnet-4-5",
		}},
	} {
		b, err := os.ReadFile(filepath.Join("testdata", "omp-switch-screens", c.file))
		if err != nil {
			t.Fatal(err)
		}
		screen := string(b)
		if !ScreenDialog(screen) {
			t.Fatalf("%s: ScreenDialog false", c.file)
		}
		p := ParsePrompt(PromptStripAnsi(screen))
		if p == nil {
			t.Fatalf("%s: no prompt", c.file)
		}
		if p.Cursor != c.cursor || !p.Bare || !p.Cancel {
			t.Fatalf("%s: cursor %d, bare %v, cancel %v", c.file, p.Cursor, p.Bare, p.Cancel)
		}
		var got []string
		for _, o := range p.Options {
			got = append(got, o.Label)
			if o.Value != "" || o.Cycles {
				t.Errorf("%s: %q read as a field: %+v", c.file, o.Label, o)
			}
		}
		if strings.Join(got, "\n") != strings.Join(c.want, "\n") {
			t.Fatalf("%s: options\n%s\nwant\n%s", c.file, strings.Join(got, "\n"), strings.Join(c.want, "\n"))
		}
		if p.Question == nil || *p.Question != "Switch Model" {
			t.Fatalf("%s: question %v", c.file, p.Question)
		}
		// The rule between the recent models and the rest is no row to
		// omp's cursor: from haiku, sonnet is three ↓ away.
		if s, ok := p.StepsTo(p.RowOfOption(3)); !ok || s != 3-c.cursor {
			t.Fatalf("%s: steps to the fourth = %d %v", c.file, s, ok)
		}
	}
}

// The sheet closed, its rows still in the scrollback above the input box,
// is no question; nor is a sheet whose search matched nothing.
func TestParsePromptOmpSwitchGone(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("testdata", "omp-switch-screens", "query.txt"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	under := strings.Join(append(append([]string{}, lines...), "", "─────", " > ", "─────"), "\n")
	if ompSwitchSheet(strings.Split(under, "\n")) != nil {
		t.Fatal("a sheet above the input box read as up")
	}
	var empty []string
	for _, l := range lines {
		if strings.Contains(l, "anthropic/claude-sonnet") {
			continue
		}
		empty = append(empty, l)
	}
	if ompSwitchSheet(empty) != nil {
		t.Fatal("a sheet with no models read as a list")
	}
}

func TestOmpSwitchCommand(t *testing.T) {
	found := false
	for _, c := range BuiltinSlashCommands("omp") {
		if c.Name == "switch" {
			found = c.Hint == "[model]" && c.Description != ""
		}
	}
	if !found {
		t.Fatal("omp's / list has no /switch")
	}
	omp := ChatPane{Agent: "omp", SessionAgent: "pi", SessionKind: "path"}
	for _, m := range []string{"/switch", " /switch", "/switch opus", "/switch @smol"} {
		if omp.CommandOpensScreen(m) {
			t.Errorf("omp %q opens the terminal", m)
		}
	}
	for _, m := range []string{"/model", "/switchx"} {
		if !omp.CommandOpensScreen(m) {
			t.Errorf("omp %q should open the terminal", m)
		}
	}
	pi := ChatPane{Agent: "pi", SessionAgent: "pi", SessionKind: "path"}
	if !pi.CommandOpensScreen("/switch") {
		t.Error("pi has no /switch of its own")
	}
}
