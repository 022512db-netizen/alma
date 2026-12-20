package ui

import (
	"fmt"
	"testing"
)

// A list following its end, first shown, builds the rows its Estimate
// fills the view with: tall rows, few of them; rows shorter than the
// estimate it builds as it lays out, so the view still shows no gap.
func TestListEstimate(t *testing.T) {
	for _, tc := range []struct {
		name     string
		rowH     float32
		estimate float64
		maxBuilt int // rows built in the first frame
	}{
		{"tall rows, default estimate", 500, 0, 1000},
		{"tall rows, estimate", 500, 400, 7},
		{"short rows, estimate", 20, 400, 1000},
	} {
		ls := ListState{FollowEnd: true, Estimate: tc.estimate}
		built := map[int]bool{}
		const n, viewH = 300, 600
		tt := NewTester(func(c *Context) {
			List(c.Key("l"), &ls, n, func(i int) {
				built[i] = true
				Column(c.Key(i)).Height(tc.rowH).FillWidth().Children(func() {
					Text(c, fmt.Sprintf("row %d", i))
				})
			}).Width(400).Height(viewH)
		}, 400, viewH)
		tt.Frame()
		first := len(built)
		if first > tc.maxBuilt {
			t.Errorf("%s: the first frame built %d rows, want %d at most", tc.name, first, tc.maxBuilt)
		}
		// Every row the view shows is there, from the last up.
		need := int(viewH/tc.rowH) + 1
		for i := n - need; i < n; i++ {
			if _, ok := tt.Find(fmt.Sprintf("row %d", i)); !ok {
				t.Errorf("%s: row %d, in view, is missing", tc.name, i)
			}
		}
		if !ls.AtEnd() {
			t.Errorf("%s: not at the end", tc.name)
		}
		t.Logf("%s: %d rows built in the first frame", tc.name, first)
	}
}
