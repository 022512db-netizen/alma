package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// TestUx22WindowTitle: the window title names the open thread and leads
// with whether it works or waits on the user.
func TestUx22WindowTitle(t *testing.T) {
	a, _ := liveApp()
	if got := a.ux22WindowTitle(); got != "Hello — Alma" {
		t.Errorf("idle: %q", got)
	}
	a.generating["t1"] = true
	if got := a.ux22WindowTitle(); got != "Working · Hello — Alma" {
		t.Errorf("working: %q", got)
	}
	s := a.msgPending()
	s.approvals = append(s.approvals, api.ApprovalRequest{RequestID: "r", ThreadID: "t1"})
	if got := a.ux22WindowTitle(); got != "Needs input · Hello — Alma" {
		t.Errorf("approval: %q", got)
	}
	s.approvals = nil
	s.questions = append(s.questions, api.QuestionRequest{ThreadID: "t2", Questions: []api.Question{{}}})
	if got := a.ux22WindowTitle(); got != "Working · Hello — Alma" {
		t.Errorf("another thread's question: %q", got)
	}
	a.current = ""
	if got := a.ux22WindowTitle(); got != "Alma" {
		t.Errorf("no thread: %q", got)
	}
}
