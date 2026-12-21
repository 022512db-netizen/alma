package herdr

import (
	"fmt"
	"strings"
	"testing"
)

// claudeModelScreen draws Claude Code's /model with models 1…total, rows
// from…from+9 in sight and the cursor on row cur: ↑ on the first row in
// sight when there are rows above it, ↓ on the last when there are rows
// below, and "… +N models" under them.
func claudeModelScreen(total, from, cur int) string {
	lines := []string{
		"────────────────────────────────────────────────────────────",
		" Select model",
		" Switch between Claude models. Your pick becomes the default for new sessions.",
		"",
	}
	to := min(total, from+9)
	for n := from; n <= to; n++ {
		mark := "  "
		switch {
		case n == cur:
			mark = "❯ "
		case n == to && to < total:
			mark = "↓ "
		case n == from && from > 1:
			mark = "↑ "
		}
		label := fmt.Sprintf("Model %d", n)
		if n == 1 {
			label += " ✔"
		}
		lines = append(lines, fmt.Sprintf(" %s%d. %s", mark, n, label))
	}
	if to < total {
		lines = append(lines, fmt.Sprintf("   … +%d models", total-to))
	}
	return strings.Join(append(lines, "", " ◐ Medium effort ←→ to adjust", " Enter to confirm · Esc to exit"), "\n")
}

func promptLabels(p *PendingPrompt) []string {
	var out []string
	for _, o := range p.Options {
		out = append(out, o.Number+" "+o.Label)
	}
	return out
}

// Claude Code's /model shows ten of fifteen models: the card read nine (the
// tenth has ↓ where the cursor goes) and lost the list once it scrolled
// (its first row is 6, not 1). Now each window is read whole, the rows out
// of sight are counted, and the windows go together into all fifteen
// (Discord: tuantuantrader).
func TestScrolledModelListReadsWhole(t *testing.T) {
	top := ParsePrompt(claudeModelScreen(15, 1, 1))
	if top == nil || len(top.Options) != 10 || top.MoreAbove != 0 || top.MoreBelow != 5 || top.Cursor != 0 {
		t.Fatalf("top window: %+v", top)
	}
	bottom := ParsePrompt(claudeModelScreen(15, 6, 15))
	if bottom == nil || len(bottom.Options) != 10 || bottom.Options[0].Number != "6" || bottom.MoreAbove != 5 || bottom.MoreBelow != 0 || bottom.Cursor != 9 {
		t.Fatalf("bottom window: %+v", bottom)
	}
	middle := ParsePrompt(claudeModelScreen(15, 3, 7))
	if middle == nil || middle.Options[0].Number != "3" || middle.MoreAbove != 2 || middle.MoreBelow != 3 {
		t.Fatalf("middle window: %+v", middle)
	}

	all := MergeScrolled(top, bottom)
	if len(all.Options) != 15 || all.MoreAbove != 0 || all.MoreBelow != 0 || all.Cursor != 14 {
		t.Fatalf("merged: %q above %d below %d cursor %d", promptLabels(all), all.MoreAbove, all.MoreBelow, all.Cursor)
	}
	for i, o := range all.Options {
		if o.Number != fmt.Sprint(i+1) || o.Selected != (i == 14) {
			t.Fatalf("row %d: %+v", i, o)
		}
	}
	// Back at the top: still all fifteen, the cursor where it is now.
	again := MergeScrolled(all, top)
	if len(again.Options) != 15 || again.Cursor != 0 || again.MoreBelow != 0 {
		t.Fatalf("top after the whole list: %q cursor %d below %d", promptLabels(again), again.Cursor, again.MoreBelow)
	}
	// A move to a row out of sight is plain arrow keys from the cursor.
	if steps, ok := again.StepsTo(12); !ok || steps != 12 {
		t.Fatalf("steps to row 13: %d %v", steps, ok)
	}
	// Two windows of one list are one question: an answer goes through
	// (hdcPromptConfirm) after the list scrolled.
	if !IsSameAsk(top, all) || !IsSameAsk(bottom, top) {
		t.Fatal("windows of one list read as another question")
	}

	// Another question, or the same words over other models, stays itself.
	other := ParsePrompt(strings.Replace(claudeModelScreen(15, 6, 15), "Model 8", "Model X", 1))
	if got := MergeScrolled(top, other); got != other || IsSameAsk(top, other) {
		t.Fatalf("a list whose rows differ was merged: %q", promptLabels(got))
	}
	yesNo := ParsePrompt("Do you want to proceed?\n❯ 1. Yes\n  2. No")
	if got := MergeScrolled(all, yesNo); got != yesNo {
		t.Fatalf("another question merged: %q", promptLabels(got))
	}
	// A numbered list in the agent's answer that starts past 1 is no
	// question: only the ↑ of a scrolled list starts one there.
	if p := ParsePrompt("Steps left:\n  3. Build\n  4. Test\n  5. Ship"); p != nil {
		t.Fatalf("read a question: %q", promptLabels(p))
	}
}
