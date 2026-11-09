package herdr

import "testing"

// Claude Code's "Teach auto mode" dialog, as the screen showed it to
// melvin0713_nnm (Discord): no numbers, fields with values, and Continue.
const teachAutoModeScreen = `  要接 #611 的话我现在就开始 ff 分支 + 重跑检查集；想先看 #634/#632 的提案内容也可以，你说。

✻ Cogitated for 5m 24s · done 20:01
────────────────────────────────────────────────────────────────────────────────
  ───────────────────────
  Teach auto mode about your environment?

  Claude Code reads this project, your recent Claude sessions, and optionally your shell history and other
  repositories. Claude analyzes this data and customizes auto mode to make better decisions.

  ❯ How you use Claude here     ‹ Mixed ›
    Also scan shell history     true
    Also scan your other repos  false

    Continue

  ←/→ to change · Enter to continue · Esc to cancel
`

func TestParsePromptBareDialog(t *testing.T) {
	if !ScreenDialog(teachAutoModeScreen) {
		t.Fatal("ScreenDialog: the hints under the dialog were not seen")
	}
	p := ParsePrompt(teachAutoModeScreen)
	if p == nil {
		t.Fatal("no prompt")
	}
	if !p.Bare || !p.Cancel {
		t.Fatalf("Bare %v Cancel %v", p.Bare, p.Cancel)
	}
	if p.Question == nil || *p.Question != "Teach auto mode about your environment?" {
		t.Fatalf("question %v", p.Question)
	}
	if p.Context == nil || len(p.Context.Title) < 40 {
		t.Fatalf("context %+v", p.Context)
	}
	want := []PromptOption{
		{Label: "How you use Claude here", Value: "Mixed", Cycles: true, Selected: true},
		{Label: "Also scan shell history", Value: "true"},
		{Label: "Also scan your other repos", Value: "false"},
		{Label: "Continue"},
	}
	if len(p.Options) != len(want) {
		t.Fatalf("options %+v", p.Options)
	}
	for i, w := range want {
		o := p.Options[i]
		if o.Label != w.Label || o.Value != w.Value || o.Cycles != w.Cycles || o.Selected != w.Selected {
			t.Errorf("option %d = %+v, want %+v", i, o, w)
		}
	}
	if p.Cursor != 0 {
		t.Fatalf("cursor %d", p.Cursor)
	}
	if s, ok := p.StepsTo(p.RowOfOption(3)); !ok || s != 3 {
		t.Fatalf("steps to Continue = %d %v", s, ok)
	}
}

// pi's select list: an arrow on the row, the keys in lower case.
func TestParsePromptBarePi(t *testing.T) {
	screen := " Which database should I use?\n\n   → Postgres\n     SQLite\n     Let me type my own\n\n ↑↓ navigate • enter select • esc cancel\n"
	p := ParsePrompt(screen)
	if p == nil || len(p.Options) != 3 || p.Options[0].Label != "Postgres" || p.Cursor != 0 {
		t.Fatalf("%+v", p)
	}
	if p.Question == nil || *p.Question != "Which database should I use?" {
		t.Fatalf("question %v", p.Question)
	}
}

// An idle Claude Code: its composer's ❯ is no question.
func TestParsePromptBareIdle(t *testing.T) {
	screen := "⏺ Done.\n\n────────\n❯ Try \"refactor the parser\"\n────────\n  ? for shortcuts      ⏵⏵ auto mode on (shift+tab to cycle)\n"
	if ScreenDialog(screen) || ParsePrompt(screen) != nil {
		t.Fatal("an idle composer was taken for a question")
	}
	working := "✻ Thinking… (12s · esc to interrupt)\n────────\n❯ \n────────\n"
	if ScreenDialog(working) || ParsePrompt(working) != nil {
		t.Fatal("a working agent was taken for a question")
	}
}

// A numbered question is read as before.
func TestParsePromptNumberedUnchanged(t *testing.T) {
	screen := " Which one?\n\n ❯ 1. Red\n   2. Blue\n\n Enter to select · Esc to cancel\n"
	p := ParsePrompt(screen)
	if p == nil || p.Bare || len(p.Options) != 2 || p.Options[1].Label != "Blue" {
		t.Fatalf("%+v", p)
	}
}
