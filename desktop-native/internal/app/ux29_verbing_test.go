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
