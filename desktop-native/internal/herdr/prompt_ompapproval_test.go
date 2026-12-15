package herdr

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func ompApprovalFixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "omp-approval-screens", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The 2026-12-15 report: omp 19.6.1's tool-approval dialog over its composer,
// with Grep/Bash tool frames directly above it. Before ompApproval +
// DividerColumn hardening, the right border was chopped, "├────" was appended
// to Deny, and the title/context bled 14 lines up into the Grep timeout.
func TestParsePromptOmpApprovalScreenshot(t *testing.T) {
	screen := ompApprovalFixture(t, "bash-screenshot.txt")
	if !ScreenDialog(screen) {
		t.Fatal("ScreenDialog false")
	}
	if InputBoxShows(screen) {
		t.Fatal("InputBoxShows true while approval box is open")
	}
	p := ParsePrompt(PromptStripAnsi(screen))
	if p == nil {
		t.Fatal("no prompt")
	}
	if p.Question == nil || *p.Question != "Allow tool: bash" {
		t.Fatalf("question = %v", p.Question)
	}
	if !p.Bare || !p.Cancel || p.Cursor != 0 {
		t.Fatalf("bare=%v cancel=%v cursor=%d", p.Bare, p.Cancel, p.Cursor)
	}
	wantOpts := []string{"Approve", "Approve bash for this session", "Deny"}
	gotOpts := make([]string, len(p.Options))
	for i, o := range p.Options {
		gotOpts[i] = o.Label
	}
	if !reflect.DeepEqual(gotOpts, wantOpts) {
		t.Fatalf("options = %#v, want %#v", gotOpts, wantOpts)
	}
	if p.Context == nil || p.Context.Command == nil || *p.Context.Command != `git log -n 15 --oneline; echo "---"; ls -la` {
		t.Fatalf("context = %+v", p.Context)
	}
	if p.Context.Raw != nil {
		t.Fatalf("unexpected raw = %q", *p.Context.Raw)
	}
	if p.Hints == nil || !strings.Contains(*p.Hints, "↑/↓ choose") {
		t.Fatalf("hints = %v", p.Hints)
	}
	if s, ok := p.StepsTo(p.RowOfOption(2)); !ok || s != 2 {
		t.Fatalf("steps to Deny = %d %v", s, ok)
	}
}

func TestParsePromptOmpApprovalNarrowAndAlign(t *testing.T) {
	screen := ompApprovalFixture(t, "narrow-bash.txt")
	if !ScreenDialog(screen) || InputBoxShows(screen) {
		t.Fatalf("ScreenDialog=%v InputBoxShows=%v", ScreenDialog(screen), InputBoxShows(screen))
	}
	p := ParsePrompt(screen)
	if p == nil || p.Context == nil || p.Context.Command == nil {
		t.Fatalf("prompt = %+v", p)
	}
	if *p.Context.Command != `git log -n 15 --oneline; echo "---"; ls …` {
		t.Fatalf("command = %q", *p.Context.Command)
	}
	whole := `git log -n 15 --oneline; echo "---"; ls -la --color=auto`
	aligned := AlignPrompt(p, []ToolCall{{ID: "c1", Name: "Bash", Input: map[string]any{"command": whole}}})
	if aligned.Context == nil || aligned.Context.Command == nil || *aligned.Context.Command != whole || !aligned.Context.FromCall {
		t.Fatalf("aligned context = %+v", aligned.Context)
	}
}

func TestParsePromptOmpApprovalGrants(t *testing.T) {
	screen := ompApprovalFixture(t, "grants.txt")
	p := ParsePrompt(screen)
	if p == nil {
		t.Fatal("no prompt")
	}
	if p.Question == nil || *p.Question != "Allow tool: write" {
		t.Fatalf("question = %v", p.Question)
	}
	wantOpts := []string{"Remember across sessions", "Approve Directory: ~/src", "Approve File", "Approve Once", "Deny"}
	gotOpts := make([]string, len(p.Options))
	for i, o := range p.Options {
		gotOpts[i] = o.Label
	}
	if !reflect.DeepEqual(gotOpts, wantOpts) {
		t.Fatalf("options = %#v, want %#v", gotOpts, wantOpts)
	}
	if p.Options[0].Checked == nil || *p.Options[0].Checked {
		t.Fatalf("remember checked = %v", p.Options[0].Checked)
	}
	if p.Cursor != 3 {
		t.Fatalf("cursor = %d, want 3", p.Cursor)
	}
	if p.Context == nil || p.Context.Raw == nil || !strings.Contains(*p.Context.Raw, "Path: ~/src/app.ts") || !strings.Contains(*p.Context.Raw, "  - app.ts") {
		t.Fatalf("context = %+v", p.Context)
	}
	// Checked state flips ☐ -> ☑ and grant labels -> Always Approve ...
	checked := strings.Replace(screen, "☐ Remember across sessions", "☑ Remember across sessions", 1)
	checked = strings.Replace(checked, "Approve Directory: ~/src", "Always Approve Directory: ~/src", 1)
	checked = strings.Replace(checked, "Approve File", "Always Approve File", 1)
	p2 := ParsePrompt(checked)
	if p2 == nil || p2.Options[0].Checked == nil || !*p2.Options[0].Checked || p2.Options[1].Label != "Always Approve Directory: ~/src" {
		t.Fatalf("checked prompt = %+v", p2)
	}
}

func TestParsePromptOmpApprovalStrictDraftingPresetsAndScrollbar(t *testing.T) {
	// Strict mode: ↑/↓ and Enter do nothing; only ctrl+q and esc answer.
	strict := ParsePrompt(ompApprovalFixture(t, "strict.txt"))
	if strict == nil || strict.Cursor != -1 {
		t.Fatalf("strict = %+v", strict)
	}
	if len(strict.Options) != 2 || strict.Options[0].Label != "Approve" || !reflect.DeepEqual(strict.OptionKeys("1"), [][]string{{"ctrl+q"}}) ||
		strict.Options[1].Label != "Deny" || !reflect.DeepEqual(strict.OptionKeys("2"), [][]string{{"esc"}}) {
		t.Fatalf("strict options = %+v", strict.Options)
	}
	if strict.Context == nil || strict.Context.Command == nil || *strict.Context.Command != "rm -rf /tmp/test-dir" ||
		!reflect.DeepEqual(strict.Context.Notes, []string{"Critical command pattern matched"}) {
		t.Fatalf("strict context = %+v", strict.Context)
	}

	// Drafting mode with highlight on Deny and send message: ctrl+q approves, enter denies and sends.
	drafting := ParsePrompt(ompApprovalFixture(t, "drafting.txt"))
	if drafting == nil || drafting.Cursor != -1 {
		t.Fatalf("drafting = %+v", drafting)
	}
	if len(drafting.Options) != 2 || !reflect.DeepEqual(drafting.OptionKeys("1"), [][]string{{"ctrl+q"}}) ||
		drafting.Options[1].Label != "Deny and send message" || !reflect.DeepEqual(drafting.OptionKeys("2"), [][]string{{"enter"}}) {
		t.Fatalf("drafting options = %+v", drafting.Options)
	}

	// ASCII and Nerd font presets.
	for _, name := range []string{"ascii.txt", "nerd.txt"} {
		s := ompApprovalFixture(t, name)
		if !ScreenDialog(s) {
			t.Fatalf("%s: ScreenDialog false", name)
		}
		p := ParsePrompt(s)
		if p == nil || *p.Question != "Allow tool: bash" || p.Cursor != 0 || len(p.Options) != 3 ||
			p.Context == nil || p.Context.Command == nil || *p.Context.Command != "ls -la" {
			t.Fatalf("%s: %+v", name, p)
		}
	}

	// Scrolled compound command details: 8-row scrollbar stripped cleanly.
	scroll := ParsePrompt(ompApprovalFixture(t, "scrollbar.txt"))
	if scroll == nil || scroll.Context == nil || scroll.Context.Raw == nil {
		t.Fatalf("scrollbar = %+v", scroll)
	}
	if strings.ContainsAny(*scroll.Context.Raw, "█│") {
		t.Fatalf("scrollbar glyphs leaked into raw:\n%s", *scroll.Context.Raw)
	}
	if !strings.Contains(*scroll.Context.Raw, "Command:\n  ✓ step 1 (allowed: rule)") {
		t.Fatalf("scrollbar raw = %q", *scroll.Context.Raw)
	}
}

func TestOmpApprovalNegativeAndHardening(t *testing.T) {
	// Quoted inside a HERDR Core <hc> note: ignored.
	hc := "<hc from=\"t7\">\n" + ompApprovalFixture(t, "bash-screenshot.txt") + "</hc>\n\n π > ◕ xhigh\n╰─\n"
	if ScreenDialog(hc) || ParsePrompt(hc) != nil {
		t.Fatal("omp approval inside <hc> note read as live dialog")
	}

	// Scrolled far above in history (more than 16 non-blank rows below): ignored.
	tail := make([]string, 20)
	for i := range tail {
		tail[i] = "output line"
	}
	old := ompApprovalFixture(t, "ascii.txt") + "\n" + strings.Join(tail, "\n")
	if ParsePrompt(old) != nil {
		t.Fatal("old scrolled-away omp approval read as live dialog")
	}

	// DividerColumn must not chop a plain box's right border.
	box := strings.Split(ompApprovalFixture(t, "bash-screenshot.txt"), "\n")
	if col, ok := DividerColumn(box); ok {
		t.Fatalf("DividerColumn chopped box border at col %d", col)
	}

	// Fallback parseBareAt must not absorb a horizontal box rule (├───┤) or scan past ╭─ Title ──╮.
	fallback := strings.Join([]string{
		"Unrelated transcript line above the box",
		"╭─ Custom picker ────────────────────────╮",
		"│ ❯ First                                │",
		"│   Second                               │",
		"├────────────────────────────────────────┤",
		"│ Enter to select · Esc to cancel        │",
		"╰────────────────────────────────────────╯",
	}, "\n")
	p := ParsePrompt(fallback)
	if p == nil {
		t.Fatal("fallback box not parsed")
	}
	if p.Question == nil || *p.Question != "Custom picker" {
		t.Fatalf("fallback question = %v, want Custom picker", p.Question)
	}
	if len(p.Options) != 2 || p.Options[0].Label != "First" || p.Options[1].Label != "Second" {
		t.Fatalf("fallback options = %+v", p.Options)
	}
}
