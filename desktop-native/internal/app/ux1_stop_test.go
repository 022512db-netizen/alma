package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

func TestUx1StopGuard(t *testing.T) {
	now := time.Unix(1000, 0)
	old := ux1Now
	ux1Now = func() time.Time { return now }
	defer func() { ux1Now = old }()
	a := &App{generating: map[string]bool{"T": true}, post: func(func()) {}}
	a.ux1Stop("T")
	if !a.ux1Stopping("T") {
		t.Fatal("not stopping after Stop")
	}
	at := a.ux1Stops["T"].at
	a.ux1Stop("T") // a second press is ignored
	if a.ux1Stops["T"].at != at {
		t.Fatal("second Stop restarted")
	}
	now = now.Add(ux1StopPatience)
	if a.ux1Stopping("T") {
		t.Fatal("Stopping… past its patience")
	}
	now = now.Add(-ux1StopPatience + time.Second)
	a.generating["T"] = false
	if a.ux1Stopping("T") || !a.ux1Guard("T") {
		t.Fatal("Send not guarded right after the stop landed")
	}
	now = now.Add(ux1StopGuard)
	if a.ux1Guard("T") || a.ux1Stops["T"] != nil {
		t.Fatal("guard outlived its window")
	}
	if a.ux1Guard("other") {
		t.Fatal("guard on a thread never stopped")
	}
}

func TestUx1QuestionKeys(t *testing.T) {
	now := time.Unix(2000, 0)
	old := ux1Now
	ux1Now = func() time.Time { return now }
	defer func() { ux1Now = old }()
	a := &App{post: func(fn func()) {}}
	s := a.msgPending()
	opts := func(l ...string) []api.QuestionOption {
		var o []api.QuestionOption
		for _, x := range l {
			o = append(o, api.QuestionOption{Label: x})
		}
		return o
	}
	s.questions = []api.QuestionRequest{{RequestID: "R", ThreadID: "T", Questions: []api.Question{
		{Question: "Which?", Options: opts("a", "b", "c")},
		{Question: "And?", MultiSelect: true, Options: opts("x", "y")},
	}}}

	// Just typed: keys stay in the composer.
	a.ux1TypedAt = now.Add(-time.Second)
	if a.ux1QuestionKey("T", ui.Key2, 0, "") {
		t.Fatal("answered while the user was typing")
	}
	now = now.Add(ux1TypingGuard)
	if a.ux1QuestionKey("T", ui.Key2, 0, "draft") || a.ux1QuestionKey("T", ui.Key2, ui.Shift, "") || a.ux1QuestionKey("other", ui.Key2, 0, "") {
		t.Fatal("answered from a non-empty composer, with a modifier, or for another thread")
	}
	if a.ux1QuestionKey("T", ui.Key5, 0, "") {
		t.Fatal("no option 5")
	}
	// The digit after the options is "Other…": it takes the keys, picks nothing.
	if !a.ux1QuestionKey("T", ui.Key4, 0, "") || !s.drafts["R"].focus || len(s.drafts["R"].sel[0]) != 0 {
		t.Fatal("4 did not open Other…")
	}
	// Put off with Later, the card leaves the composer's keys alone.
	s.later["R"] = true
	if a.ux1QuestionKey("T", ui.Key2, 0, "") {
		t.Fatal("answered a question put off with Later")
	}
	delete(s.later, "R")
	if !a.ux1QuestionKey("T", ui.Key2, 0, "") {
		t.Fatal("2 did not pick")
	}
	d := s.drafts["R"]
	if len(d.sel[0]) != 1 || d.sel[0][0] != "b" {
		t.Fatalf("picked %v", d.sel[0])
	}
	if !a.ux1QuestionKey("T", ui.KeyEnter, 0, "") || d.idx != 1 {
		t.Fatal("Enter did not go to the next question")
	}
	if a.ux1QuestionKey("T", ui.KeyEnter, 0, "") {
		t.Fatal("Enter submitted an unanswered question")
	}
	a.ux1QuestionKey("T", ui.Key1, 0, "")
	a.ux1QuestionKey("T", ui.Key2, 0, "")
	a.ux1QuestionKey("T", ui.Key1, 0, "") // multi-select toggles
	if len(d.sel[1]) != 1 || d.sel[1][0] != "y" {
		t.Fatalf("multi %v", d.sel[1])
	}
}
