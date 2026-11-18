package app

import "testing"

// A program that asked for focus events hears the terminal gain and lose
// the focus, once per change; one that didn't hears nothing (after T3Code
// #37066).
func TestTermFocusReports(t *testing.T) {
	ss := &artTermSession{vt: newVT(80, 24)}
	if got := ss.focusReport(true); got != "" {
		t.Fatalf("unasked report %q", got)
	}
	ss.focusReport(false)
	ss.vt.Write([]byte("\x1b[?1004h"))
	steps := []struct {
		focused bool
		want    string
	}{{true, "\x1b[I"}, {true, ""}, {false, "\x1b[O"}, {false, ""}, {true, "\x1b[I"}}
	for i, s := range steps {
		if got := ss.focusReport(s.focused); got != s.want {
			t.Fatalf("step %d focused=%v: %q, want %q", i, s.focused, got, s.want)
		}
	}
	ss.vt.Write([]byte("\x1b[?1004l"))
	if got := ss.focusReport(false); got != "" {
		t.Fatalf("report after 1004l: %q", got)
	}
}
