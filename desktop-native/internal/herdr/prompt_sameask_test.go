package herdr

import "testing"

// ftrybe on Discord: a second click in a multiple choice, made before the
// screen was read again after the first, saw the ticks from before it.
func TestIsSameAskIgnoresTicks(t *testing.T) {
	q := "Which ones?"
	yes, no := true, false
	ask := func(a, b *bool) *PendingPrompt {
		return &PendingPrompt{Question: &q, Options: []PromptOption{
			{Number: "1", Label: "Alpha", Checked: a},
			{Number: "2", Label: "Beta", Checked: b},
		}}
	}
	before, after := ask(&no, &no), ask(&yes, &no)
	if IsSameQuestion(before, after) {
		t.Fatal("IsSameQuestion still tells the ticks apart")
	}
	if !IsSameAsk(before, after) {
		t.Fatal("the same question with other ticks is another question")
	}
	other := "Which others?"
	moved := ask(&no, &no)
	moved.Question = &other
	if IsSameAsk(before, moved) {
		t.Fatal("another question passes as the one seen")
	}
	relabeled := ask(&no, &no)
	relabeled.Options[1].Label = "Gamma"
	if IsSameAsk(before, relabeled) {
		t.Fatal("other options pass as the ones seen")
	}
	if before.Options[0].Checked == nil {
		t.Fatal("IsSameAsk changed the prompt it compared")
	}
}
