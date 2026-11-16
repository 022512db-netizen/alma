package ui

import (
	"strconv"
	"strings"
	"testing"

	"github.com/egoist/mygo/transfer"
)

// A selection in a List keeps its ends as their rows scroll away: a
// Shift-click far down extends it from the row it began on, and Copy takes
// the rows between, which the list no longer built. Select All tells the
// container's CopyData, whose rows in view are not all of it.
func TestListSelectionScrolledAway(t *testing.T) {
	var ls ListState
	all := false
	tt := NewTester(func(c *Context) {
		List(c.Key("l"), &ls, 200, func(i int) {
			Text(c.Key(i), "line "+strconv.Itoa(i)).Height(20)
		}).Width(400).Height(300).Selectable().CopyData(func(parts []SelectedText) transfer.Data {
			if len(parts) > 0 && parts[0].All {
				all = true
			}
			// The rows between the ends, built or not, as an app's
			// source view copies its lines.
			if len(parts) == 0 {
				return transfer.TextData("")
			}
			from, _ := strconv.Atoi(strings.TrimPrefix(parts[0].Text, "line "))
			to, _ := strconv.Atoi(strings.TrimPrefix(parts[len(parts)-1].Text, "line "))
			var lines []string
			for i := from; i <= to; i++ {
				lines = append(lines, "line "+strconv.Itoa(i))
			}
			return transfer.TextData(strings.Join(lines, "\n"))
		})
	}, 400, 300)
	tt.Frame()
	r, ok := tt.Find("line 2")
	if !ok {
		t.Fatal("no line 2")
	}
	tt.ClickAt(r.X+1, r.Y+r.H/2)
	tt.Frame()
	for i := 0; i < 100; i++ {
		if r2, ok := tt.Find("line 150"); ok && r2.H > 0 && r2.Y+r2.H < 300 {
			break
		}
		tt.Scroll(200, 150, 0, 100)
		tt.Frame()
	}
	r2, ok := tt.Find("line 150")
	if !ok || r2.H == 0 {
		t.Fatal("line 150 not shown")
	}
	tt.ClickAtWith(Shift, r2.X+r2.W/2, r2.Y+r2.H/2) // past the text, off the bar
	tt.Frame()
	tt.Key(Cmd, KeyC)
	tt.Frame()
	got := tt.Clipboard()
	if n := strings.Count(got, "\n") + 1; n != 149 || !strings.HasPrefix(got, "line 2") || !strings.HasSuffix(got, "line 150") {
		t.Fatalf("copied %d lines: %q…%q", n, got[:min(len(got), 20)], got[max(0, len(got)-20):])
	}
	if all {
		t.Fatal("a Shift-click selection told CopyData it was all")
	}
	tt.Key(Cmd, KeyA)
	tt.Frame()
	tt.Key(Cmd, KeyC)
	tt.Frame()
	if !all {
		t.Fatal("Select All did not tell CopyData")
	}
}
