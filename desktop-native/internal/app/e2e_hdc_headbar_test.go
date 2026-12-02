//go:build e2e

package app

import (
	"math"
	"strings"
	"testing"
	"time"
)

// A herdr chat's title row is up in the window's top strip, past back and
// forward, on the line of the dock's tabs, not on a row of its own under
// the strip (the user: "这一块是不是可以放在最顶部来节省显示空间？当然要跟
// 右边侧边栏的那上面的Tab那一行水平对齐").
func TestE2EHdcHeadInTopBar(t *testing.T) {
	hdcE2EDock, hdcE2EBar = true, true
	t.Cleanup(func() { hdcE2EDock, hdcE2EBar = false, false })
	e := hdcE2ESetup(t, false)
	a, tt := e.a, e.tt
	tt.Frame()
	title := hdcTestSelect(a).Pane.ConversationTitle()
	e.until(t, "p1's title", func() bool { return tt.HasText(title) })
	e.until(t, "the dock's rail", func() bool { return tt.HasText("Files") })
	if err := tt.Click("Files"); err != nil {
		t.Fatalf("%v; texts: %s", err, strings.Join(tt.Texts(), " | "))
	}
	s := a.artS()
	e.p.until(t, "the dock open", 20*time.Second, tt, func() bool { return s.open })
	tt.Move(640, 300)
	e.idle(800 * time.Millisecond)
	shot(t, tt, "hdc-head-in-bar")

	tr, _ := tt.Find(title)
	if tr.Y+tr.H > 39 {
		t.Fatalf("the title is at y %.1f–%.1f, under the top strip", tr.Y, tr.Y+tr.H)
	}
	mid := tr.Y + tr.H/2
	// …and on the traffic lights' line, with the sidebar cluster's
	// buttons ("这里竟然没有对齐，而且上下竟然不是垂直居中的").
	if math.Abs(float64(mid-chromeMid)) > 1 {
		t.Fatalf("the title's middle is at %.1f, the traffic lights' at %.1f", mid, chromeMid)
	}
	var tabs []float32
	for _, r := range tt.FindAll("Changes") {
		if r.X > tr.X+tr.W && math.Abs(float64(r.Y+r.H/2-mid)) <= 1.5 {
			return
		}
		tabs = append(tabs, r.Y+r.H/2)
	}
	t.Fatalf("the title's middle is at %.1f, the dock's tabs' at %v", mid, tabs)
}
