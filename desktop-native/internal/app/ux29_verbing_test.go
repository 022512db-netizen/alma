package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// TestUx29VerbIng: a call still at work reads in the present, a done one in
// the past.
func TestUx29VerbIng(t *testing.T) {
	in := []byte(`{"command":"go test","description":"Run tests"}`)
	run := msgRowFor(&api.Part{Type: "tool-Bash", State: "input-available", Input: in})
	done := msgRowFor(&api.Part{Type: "tool-Bash", State: "output-available", Input: in})
	if run.verb != "Running" || done.verb != "Ran" {
		t.Fatalf("running %q, done %q", run.verb, done.verb)
	}
	rd := msgRowFor(&api.Part{Type: "tool-Read", State: "input-streaming", Input: []byte(`{"file_path":"/a/b.go"}`)})
	if rd.verb != "Reading" {
		t.Fatalf("read %q", rd.verb)
	}
}

// TestUx29Waiting: a call held for approval says so, in its row and in the
// group header, instead of reading as already run.
func TestUx29Waiting(t *testing.T) {
	in := []byte(`{"command":"rm -rf x","description":"Remove the build cache"}`)
	r := msgRowFor(&api.Part{Type: "tool-Bash", State: "approval-requested", Input: in})
	if !r.waiting || r.running || r.verb != "Run" {
		t.Fatalf("row %+v", r)
	}
	m := &api.Message{Message: api.UIMessage{Parts: []api.Part{{Type: "tool-Bash", State: "approval-requested", Input: in}}}}
	ph := &msgPhase{kind: "running", items: []int{0}}
	if v, rest := msgPhaseLabel(m, ph, true, 0); v != "Waiting for approval" || rest != "Remove the build cache" {
		t.Fatalf("header %q %q", v, rest)
	}
}
