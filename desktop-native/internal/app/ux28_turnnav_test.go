package app

import "testing"

// Turns start at rows 0, 3 and 7 of a ten-row thread.
func TestUx28Target(t *testing.T) {
	turns := []cvTurn{{msg: 0}, {msg: 3}, {msg: 7}}
	ofMsg := []int{0, 0, 0, 1, 1, 1, 1, 2, 2, 2}
	cases := []struct {
		name                   string
		first, last, pinned, d int
		atEnd                  bool
		row                    int
		end                    bool
	}{
		{"at the end, last prompt in view: up goes a turn back", 7, 9, -1, -1, true, 3, false},
		{"at the end, last prompt scrolled off: up goes to it", 8, 9, -1, -1, true, 7, false},
		{"on a prompt: up goes a turn back", 3, 6, -1, -1, false, 0, false},
		{"mid-turn: up goes to the turn's prompt", 4, 6, -1, -1, false, 3, false},
		{"first turn at the top: nothing above", 0, 2, -1, -1, false, -1, false},
		{"down goes to the next prompt", 3, 6, -1, 1, false, 7, false},
		{"down from the last turn goes to the end", 7, 8, -1, 1, false, -1, true},
		{"down at the end goes nowhere", 7, 9, -1, 1, true, -1, false},
		{"a glide steps on from its target", 0, 2, 3, 1, false, 7, false},
		{"up from a glide's target", 7, 9, 3, -1, true, 0, false},
	}
	for _, c := range cases {
		row, end := ux28Target(turns, ofMsg, c.first, c.last, c.atEnd, c.pinned, c.d)
		if row != c.row || end != c.end {
			t.Errorf("%s: got (%d, %v), want (%d, %v)", c.name, row, end, c.row, c.end)
		}
	}
	// Prompts on rows 3 and 4 in a row (T3Code #33036): with row 3 on top,
	// ↑ goes to the turn before, not to row 3 again, and ↓ to row 4.
	adj := []cvTurn{{msg: 0}, {msg: 3}, {msg: 4}, {msg: 7}}
	adjOf := []int{0, 0, 0, 1, 2, 2, 2, 3, 3, 3}
	if row, _ := ux28Target(adj, adjOf, 3, 9, false, -1, -1); row != 0 {
		t.Errorf("adjacent prompts, up: got %d, want 0", row)
	}
	if row, _ := ux28Target(adj, adjOf, 3, 9, false, -1, 1); row != 4 {
		t.Errorf("adjacent prompts, down: got %d, want 4", row)
	}
	if row, end := ux28Target(nil, nil, 0, 0, false, -1, 1); row != -1 || end {
		t.Error("no turns: should go nowhere")
	}
}
