package herdr

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// pi's /model list as the user's pane showed it (2026-12-06): the model in
// use marked ✓ between the cursor and its name, a row wrapped at the
// pane's edge, a summary with a numbered list above.
const piModelScreen = `  1. 桌面 v0.4.1707 已发布
  2. iOS 1.69 已上传
 Model: qoder/qmodel_38max
────────────────────────────────────────────────────────────────────

Only showing models from configured providers. Use /login to add
providers.

>

→ ✓ qoder/qmodel_38max (Qwen3.8-Max · Qoder) [magpie]
    auto/gemini-4-neon (Gemini 4 Neon · routing group) [magpie] ·
default
    claude-fable-5 [anthropic]
    claude-haiku-4-5 (Claude Haiku 4.5 (latest)) [anthropic]
  (1/762)

  Model Name: Qwen3.8-Max · Qoder

  Model catalogs refreshed.

  Enter to select · Ctrl+S to set as default · Escape/Ctrl+C to
cancel
────────────────────────────────────────────────────────────────────
~/workspace/projects/alma (desktop-native-mygo)
↑2.1M ↓162k R72M CH99.7% $19.523 364.6%/180k (auto)  qoder/qmodel_38
`

func TestParsePromptPiModel(t *testing.T) {
	if !ScreenDialog(piModelScreen) {
		t.Fatal("ScreenDialog: the hints under the list were not seen")
	}
	p := ParsePrompt(piModelScreen)
	if p == nil {
		t.Fatal("no prompt")
	}
	if !p.Bare || !p.Cancel || p.Cursor != 0 {
		t.Fatalf("Bare %v Cancel %v Cursor %d", p.Bare, p.Cancel, p.Cursor)
	}
	want := []string{
		"qoder/qmodel_38max (Qwen3.8-Max · Qoder) [magpie] ✓",
		"auto/gemini-4-neon (Gemini 4 Neon · routing group) [magpie] · default",
		"claude-fable-5 [anthropic]",
		"claude-haiku-4-5 (Claude Haiku 4.5 (latest)) [anthropic]",
	}
	var got []string
	for _, o := range p.Options {
		got = append(got, o.Label)
		if o.Value != "" || o.Cycles {
			t.Errorf("%q read as a field: %+v", o.Label, o)
		}
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("options\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if p.Question == nil || *p.Question != "Only showing models from configured providers. Use /login to add providers." {
		t.Fatalf("question %v", p.Question)
	}
	if p.Context != nil {
		t.Fatalf("context %+v", p.Context)
	}
	if s, ok := p.StepsTo(p.RowOfOption(2)); !ok || s != 2 {
		t.Fatalf("steps to claude-fable-5 = %d %v", s, ok)
	}
}

// The cursor off the model in use: the ✓ row sits two cells left of the
// names, the cursor row's name where the others are.
func TestParsePromptPiModelCursorMoved(t *testing.T) {
	screen := "──────────\n\nOnly showing models from configured providers.\n\n> fable\n\n  ✓ claude-fable-5 [anthropic]\n→   claude-fable-5-1 [anthropic]\n    claude-fable-5-2 [anthropic]\n\n  Model Name: Claude Fable 5.1\n\n  Enter to select · Ctrl+S to set as default · Escape/Ctrl+C to cancel\n──────────\n"
	p := ParsePrompt(screen)
	if p == nil || len(p.Options) != 3 || p.Cursor != 1 {
		t.Fatalf("%+v", p)
	}
	if p.Options[0].Label != "claude-fable-5 [anthropic] ✓" || p.Options[1].Label != "claude-fable-5-1 [anthropic]" {
		t.Fatalf("%+v", p.Options)
	}
	if p.Question == nil || *p.Question != "Only showing models from configured providers." {
		t.Fatalf("question %v", p.Question)
	}
}

// The same list as pi 1.7.0 drew it in a 70×40 tmux pane (capture-pane),
// the cursor on the model in use and then two rows down.
func TestParsePromptPiModelCaptured(t *testing.T) {
	for _, c := range []struct {
		file   string
		cursor int
	}{{"cursor-on-current.txt", 0}, {"cursor-moved.txt", 2}} {
		b, err := os.ReadFile(filepath.Join("testdata", "pi-model-screens", c.file))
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
		if len(p.Options) != 10 || p.Cursor != c.cursor || !p.Bare || !p.Cancel {
			t.Fatalf("%s: %d options, cursor %d, bare %v, cancel %v", c.file, len(p.Options), p.Cursor, p.Bare, p.Cancel)
		}
		if got := p.Options[0].Label; got != "auto/gemini-4-neon (Gemini 4 Neon · routing group) [magpie] · default ✓" {
			t.Fatalf("%s: first %q", c.file, got)
		}
		if got := p.Options[2].Label; got != "claude-fable-5-1 [anthropic]" {
			t.Fatalf("%s: third %q", c.file, got)
		}
		if p.Question == nil || *p.Question != "Only showing models from configured providers. Use /login to add providers." {
			t.Fatalf("%s: question %v", c.file, p.Question)
		}
	}
}
