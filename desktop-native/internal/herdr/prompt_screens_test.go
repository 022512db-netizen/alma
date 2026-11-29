package herdr

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// The screens in testdata/permission-screens are real panes (see its
// README); every client reads them the same way.

func screenFixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "permission-screens", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func fixtureCommand(t *testing.T, name string) string {
	return strings.TrimSuffix(screenFixture(t, name), "\n")
}

func parsedContext(t *testing.T, screen string) (*PendingPrompt, *PromptContext) {
	t.Helper()
	p := ParsePrompt(PromptStripAnsi(screen))
	if p == nil || p.Context == nil {
		t.Fatalf("prompt %+v, no context", p)
	}
	return p, p.Context
}

// endsLike: the command on screen is the end of the whole one, row for row
// (the screen's start is cut off), and holds at least min rows.
func endsLike(t *testing.T, got, whole string, min int) {
	t.Helper()
	g := strings.Split(got, "\n")
	w := strings.Split(whole, "\n")
	for i := range w {
		w[i] = strings.TrimRight(w[i], " ")
	}
	if len(g) < min || len(g) > len(w) {
		t.Fatalf("command has %d rows, want %d..%d:\n%s", len(g), min, len(w), got)
	}
	tail := w[len(w)-len(g):]
	// The first row on screen may be the end of a row the terminal wrapped.
	if !strings.HasSuffix(tail[0], g[0]) {
		t.Errorf("first row %q is not the end of %q", g[0], tail[0])
	}
	if !reflect.DeepEqual(g[1:], tail[1:]) {
		t.Errorf("command rows:\n%s\nwant:\n%s", strings.Join(g[1:], "\n"), strings.Join(tail[1:], "\n"))
	}
}

func TestPromptScreenFromReport(t *testing.T) {
	// The 2026-11-30 report: a heredoc taller than the pane, its title off
	// the top; the GUI showed the question alone.
	screen := screenFixture(t, "screenshot-2026-11-30-112x33.txt")
	p, ctx := parsedContext(t, screen)
	if *p.Question != "Do you want to proceed?" || len(p.Options) != 2 || p.Options[0].Label != "Yes" || p.Options[1].Label != "No" || !p.Cancel {
		t.Fatalf("prompt %+v", p)
	}
	if !ctx.Clipped || ctx.Title != "" || ctx.Command == nil || ctx.Raw != nil {
		t.Fatalf("context %+v", ctx)
	}
	whole := fixtureCommand(t, "heredoc.command")
	endsLike(t, *ctx.Command, whole, 20)
	if !strings.Contains(*ctx.Command, `grep -n "^  const draw = () => {" internal/gui/assets/app.js | awk -F: '$1>11700'`) ||
		!strings.Contains(*ctx.Command, "    const mt = pick.modelPicker && modelTag(tagFor(o.ref, o.tag));") {
		t.Errorf("command:\n%s", *ctx.Command)
	}
	note := "Claude Code can't be sure it read this command the way the shell will, so it can't rule out a dangerous removal. Read the command, and don't go ahead if you can't tell what it does."
	if !reflect.DeepEqual(ctx.Notes, []string{note}) {
		t.Errorf("notes %q", ctx.Notes)
	}
	if p.Hints == nil || *p.Hints != "Esc to cancel · Tab to amend · ctrl+x ctrl+k twice to stop background agents" {
		t.Errorf("hints %v", p.Hints)
	}
	// The transcript's call has the whole command, its start included.
	a := AlignPrompt(p, []ToolCall{{Name: "Bash", Input: map[string]any{"command": whole, "description": "Patch app.js"}}})
	if a.Context == nil || *a.Context.Command != whole || !a.Context.FromCall || a.Context.Title != "Bash command" ||
		!reflect.DeepEqual(a.Context.Notes, []string{note}) || !reflect.DeepEqual(a.Context.Detail, []string{"Patch app.js"}) {
		t.Fatalf("aligned %+v", a.Context)
	}
	// A call whose command the screen's isn't part of stays out.
	b := AlignPrompt(p, []ToolCall{{Name: "Bash", Input: map[string]any{"command": "ls -la"}}})
	if b.Context.FromCall || *b.Context.Command != *ctx.Command {
		t.Fatalf("aligned with another call: %+v", b.Context)
	}
}

func TestPromptScreenLongNarrow(t *testing.T) {
	// 50 columns: words cut at the edge, Chinese, a tab, past the top.
	screen := screenFixture(t, "long-narrow-50x30.ansi")
	p, ctx := parsedContext(t, screen)
	if len(p.Options) != 4 || !ctx.Clipped || ctx.Command == nil {
		t.Fatalf("prompt %+v context %+v", p, ctx)
	}
	whole := fixtureCommand(t, "long.command")
	cmd := *ctx.Command
	// A word cut at the right edge is one word again.
	for _, w := range []string{"a-very-long-directory-name/with/many/nested/levels/and/a/file-name-that-goes-on.txt", "'s/说明/描述/g'", "rm -f /tmp/claude-501/long-out.tsv"} {
		if !strings.Contains(cmd, w) {
			t.Errorf("%q not in:\n%s", w, cmd)
		}
	}
	// The terminal shows the tab as a space; else row for row.
	endsLike(t, cmd, strings.ReplaceAll(whole, "\t", " "), 3)
	if !reflect.DeepEqual(ctx.Notes, []string{"sed command contains operations that require explicit approval (e.g., write commands, execute commands)"}) {
		t.Errorf("notes %q", ctx.Notes)
	}
	if p.Hints == nil || *p.Hints != "Esc to cancel · Tab to amend" {
		t.Errorf("hints %v", p.Hints)
	}
	a := AlignPrompt(p, []ToolCall{{Name: "Bash", Input: map[string]any{"command": whole}}})
	if *a.Context.Command != whole || !a.Context.FromCall {
		t.Fatalf("aligned %+v", a.Context)
	}
}

func TestPromptScreenWholePanel(t *testing.T) {
	// The panel's rule is 39 rows above the question: all of it is read.
	for _, name := range []string{"heredoc-full-120x75.txt", "heredoc-full-120x75.ansi"} {
		p, ctx := parsedContext(t, screenFixture(t, name))
		if ctx.Clipped || ctx.Title != "Bash command" || ctx.Command == nil {
			t.Fatalf("%s: context %+v", name, ctx)
		}
		if *ctx.Command != fixtureCommand(t, "heredoc.command") {
			t.Errorf("%s: command:\n%s", name, *ctx.Command)
		}
		want := []string{`Tip: auto mode handles these prompts for you — choose "switch to auto mode" below`, "Run the cmd.txt script verbatim"}
		if !reflect.DeepEqual(ctx.Detail, want) || !reflect.DeepEqual(ctx.Notes, []string{"This command requires approval"}) {
			t.Errorf("%s: detail %q notes %q", name, ctx.Detail, ctx.Notes)
		}
		if len(p.Options) != 4 || p.Hints == nil || *p.Hints != "Esc to cancel · Tab to amend" {
			t.Errorf("%s: %+v", name, p)
		}
	}
}

func TestPromptScreenOverflow(t *testing.T) {
	p, ctx := parsedContext(t, screenFixture(t, "heredoc-overflow-112x33.txt"))
	if !ctx.Clipped || ctx.Command == nil || len(p.Options) != 4 {
		t.Fatalf("context %+v", ctx)
	}
	endsLike(t, *ctx.Command, fixtureCommand(t, "heredoc.command"), 20)
	if !reflect.DeepEqual(ctx.Notes, []string{"This command requires approval"}) {
		t.Errorf("notes %q", ctx.Notes)
	}
}

func TestPromptScreenNarrowCJK(t *testing.T) {
	p, ctx := parsedContext(t, screenFixture(t, "cjk-narrow-56x30.txt"))
	if ctx.Clipped || ctx.Title != "Bash command" || ctx.Command == nil {
		t.Fatalf("context %+v", ctx)
	}
	// One line, wrapped five times, some of it mid-phrase.
	if *ctx.Command != fixtureCommand(t, "cjk.command") {
		t.Errorf("command:\n%s\nwant:\n%s", *ctx.Command, fixtureCommand(t, "cjk.command"))
	}
	want := []string{`Tip: auto mode handles these prompts for you — choose "switch to auto mode" below`, "Run the narrow.txt command verbatim"}
	if !reflect.DeepEqual(ctx.Detail, want) || !reflect.DeepEqual(ctx.Notes, []string{"This command requires approval"}) {
		t.Errorf("detail %q notes %q", ctx.Detail, ctx.Notes)
	}
	if p.Options[1].Label != "Yes, and don’t ask again for: printf *" {
		t.Errorf("options %+v", p.Options)
	}
}

func TestPromptScreenQuotedNote(t *testing.T) {
	_, ctx := parsedContext(t, screenFixture(t, "rm-note-100x40.ansi"))
	if ctx.Title != "Bash command" || !reflect.DeepEqual(ctx.Detail, []string{"Run the rm.txt command verbatim"}) {
		t.Fatalf("context %+v", ctx)
	}
	want := "d=$(mktemp -d /tmp/claude-501/prx.XXXX); cat > \"$d/a.txt\" <<EOF\nx ${HOME%/*} $(echo '\"';)\nEOF\nrm -rf \"$d\"/${X:-a}.txt \"$d\""
	if ctx.Command == nil || *ctx.Command != want {
		t.Errorf("command %v", ctx.Command)
	}
	note := "Dangerous rm operation on possibly-empty variable path: \"$d\"/${X:-a}.txt in `rm -rf \"$d\"/${X:-a}.txt \"$d\"` (use a literal path: this check cannot verify part of this target)"
	if !reflect.DeepEqual(ctx.Notes, []string{note}) {
		t.Errorf("notes %q", ctx.Notes)
	}
}

func TestPromptScreenRawFallback(t *testing.T) {
	// Rows that read as no panel are kept as the screen shows them.
	screen := "──────────────────────────────\n Quick safety check: do you trust\n this folder?\n\n   Security guide\n\n Trust it?\n ❯ 1. Yes\n   2. No"
	_, ctx := parsedContext(t, screen)
	if ctx.Raw == nil || *ctx.Raw != "Quick safety check: do you trust\nthis folder?\n\n  Security guide" || ctx.Command != nil {
		t.Fatalf("context %+v", ctx)
	}
	screen = "──────────────────────────────\n │ quoted first\n   odd   layout\n\n Do you want to proceed?\n ❯ 1. Yes\n   2. No"
	_, ctx = parsedContext(t, screen)
	if ctx.Raw == nil || *ctx.Raw != "│ quoted first\n  odd   layout" || ctx.Command != nil {
		t.Fatalf("raw %+v", ctx)
	}
	// Nothing above the question: nothing to show.
	if p := ParsePrompt("Pick one\n❯ 1. Red\n  2. Blue"); p.Context != nil {
		t.Fatalf("context %+v", p.Context)
	}
}
