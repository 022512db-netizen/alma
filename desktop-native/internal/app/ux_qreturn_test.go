package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// A question that goes away unanswered gives its typed answer back to the
// thread's composer (T3Code #38005); one being answered keeps it.
func TestQuestionAnswerReturnsToComposer(t *testing.T) {
	a, _ := liveApp()
	if a.draft == nil {
		a.draft = map[string]string{}
	}
	s := a.msgPending()
	s.questions = []api.QuestionRequest{{RequestID: "r1", ThreadID: "t1"}, {RequestID: "r2", ThreadID: "t2"}}
	s.drafts["r1"] = &msgQDraft{custom: []string{"  use the blue one ", "", "and ship it"}, thread: "t1"}
	s.drafts["r2"] = &msgQDraft{custom: []string{"mine"}, thread: "t2"}
	a.draft["t1"] = "half a thought\n"

	a.msgQReturnDrafts(s)
	if a.draft["t1"] != "half a thought\n" || s.drafts["r1"] == nil {
		t.Fatalf("a pending question gave its answer away: %q", a.draft["t1"])
	}

	s.responding["r2"] = true // being submitted: the card's answer is the reply
	s.questions = nil
	a.msgQReturnDrafts(s)
	if got, want := a.draft["t1"], "half a thought\n\nuse the blue one\n\nand ship it"; got != want {
		t.Fatalf("composer = %q, want %q", got, want)
	}
	if s.drafts["r1"] != nil {
		t.Fatal("returned draft kept")
	}
	if a.draft["t2"] != "" || s.drafts["r2"] == nil {
		t.Fatalf("an answer being submitted went to the composer: %q", a.draft["t2"])
	}
}
