//go:build e2e

package app

import (
	"math"
	"testing"

	"github.com/egoist/mygo/ui"
)

// sbTextInsets is how far the list's text keeps from the window's edge
// (a section label's start) and from the hairline (the last of a row's
// figures).
func sbTextInsets(tt *ui.Tester, w float32, label, figure string) (left, right float32) {
	// A header labeled the same is wider than its text: the text starts
	// furthest in.
	left = -1
	for _, r := range tt.FindAll(label) {
		if r.W > 0 {
			left = max(left, r.X)
		}
	}
	rs := tt.FindAll(figure)
	if len(rs) == 0 {
		return left, -1
	}
	return left, w + 10 - (rs[0].X + rs[0].W)
}

// sbCheckInsets: Alma's list and Herdr's keep the same room on both sides,
// the same in both (the user: "这两种Sidebar中的列表与两侧的间距是不一致的。
// 我希望达成一致").
func sbCheckInsets(t *testing.T, name string, left, right float32) {
	t.Helper()
	t.Logf("%s: text %.1f from the left, %.1f from the right", name, left, right)
	if math.Abs(float64(left-right)) > 2 || left < 23 || left > 26.5 || right < 23 || right > 26.5 {
		t.Fatalf("%s's list keeps %.1f on the left and %.1f on the right; want both ≈24.5", name, left, right)
	}
}

func TestE2EHdsListInsets(t *testing.T) {
	e := hdcE2ESetup(t, false)
	a, tt := e.a, e.tt
	e.until(t, "the agents list", func() bool { return tt.HasText("Working") })
	e.idle(500e6)
	shot(t, tt, "hds-insets")
	l, r := sbTextInsets(tt, a.sb.width, "Working", "11/2")
	sbCheckInsets(t, "Herdr", l, r)
}
