package app

import (
	"strings"
	"testing"
)

// TestCmpRefInsertExternal: "Reference this" lands at the focused
// composer's caret (else the end) as "@label " without eating an @query,
// and sends as @[label](uri).
func TestCmpRefInsertExternal(t *testing.T) {
	a := &App{draft: map[string]string{}}
	a.cmp.caret = -1
	a.draft["t1"] = "hello world"
	a.cmpRefInsertExternal("t1", "Plan", "alma://thread/x", true)
	if got := a.draft["t1"]; got != "hello world @Plan " {
		t.Fatalf("end insert: %q", got)
	}
	if a.cmp.refFocus == nil || *a.cmp.refFocus != "t1" || a.cmp.caretKey != "t1" || a.cmp.caret != len("hello world @Plan ") {
		t.Fatalf("focus/caret: %+v", a.cmp)
	}
	s := a.cmpRefS()
	s.key, s.focused, s.caret = "t2", true, 2
	a.draft["t2"] = "ab @q cd"
	a.cmpRefInsertExternal("t2", "Doc", "alma://file/y", false)
	if got := a.draft["t2"]; got != "ab@Doc  @q cd" && got != "ab @Doc  @q cd" {
		t.Fatalf("caret insert: %q", got)
	}
	if m := a.cmpRefMaterialize("t2", a.draft["t2"]); !strings.Contains(m, "@[Doc](alma://file/y)") || !strings.Contains(m, "@q") {
		t.Fatalf("materialize: %q", m)
	}
}
