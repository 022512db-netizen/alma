package herdr

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A HERDR Core note typed into a lead Claude carries a child's last lines:
// its numbered choice and "Esc to cancel" are the child's, not a dialog on
// this screen (X: @Orz_C).
const hcNoteScreen = `⏺ Started t7 on the build.

❯ <hc>t7 build exited (exit 0). Last lines:
  Do you want to proceed?
  ❯ 1. Yes
    2. No
  Esc to cancel
  Read: hc read t7</hc>
────────────────────────────────────────
❯ 
────────────────────────────────────────
`

func TestHcNoteIsNoDialog(t *testing.T) {
	if ScreenDialog(hcNoteScreen) {
		t.Error("an hc note's hint read as the screen's dialog")
	}
	if p := ParsePrompt(hcNoteScreen); p != nil {
		t.Errorf("an hc note's list read as a question: %+v", p)
	}
	// Without the marks, in the input box's place where a dialog stands, it
	// is a dialog: the test reads what it means to.
	unmarked := strings.NewReplacer("<hc>", "", "</hc>", "").Replace(hcNoteScreen)
	bare := strings.TrimSuffix(unmarked, "────────────────────────────────────────\n❯ \n────────────────────────────────────────\n")
	if !ScreenDialog(bare) || ParsePrompt(bare) == nil {
		t.Fatal("the screen without hc marks should read as a dialog")
	}
	// Left above the input box, it is the transcript's (X: @Orz_C).
	if ScreenDialog(unmarked) || ParsePrompt(unmarked) != nil {
		t.Error("a list above the input box read as a dialog")
	}
}

// A message from another terminal, still being sent (no </hc> on screen),
// stops at the input box's edge.
func TestHcNoteCutOff(t *testing.T) {
	screen := "❯ <hc from=\"t6k\">pick one:\n  1. Yes\n  2. No\n  Enter to confirm\n" +
		"────────────────\n❯ \n────────────────\n"
	if ScreenDialog(screen) || ParsePrompt(screen) != nil {
		t.Error("a cut-off hc message read as a dialog")
	}
}

// A real question under an hc message is still read: the core fixture,
// AskUserQuestion's JSON in the message and its dialog under it.
func TestHcNoteKeepsTheDialogUnderIt(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("testdata", "ask-screens", "cjk-56x47-core.ansi"))
	if err != nil {
		t.Fatal(err)
	}
	plain := PromptStripAnsi(string(b))
	if !ScreenDialog(string(b)) {
		t.Fatal("the dialog under the hc message is not seen")
	}
	p := ParsePrompt(plain)
	if p == nil || len(p.Options) < 4 || !strings.HasPrefix(p.Options[0].Label, "Android") {
		t.Fatalf("the dialog's choices: %+v", p)
	}
}
