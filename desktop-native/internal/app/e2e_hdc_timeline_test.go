//go:build e2e

package app

// The conversation timeline in an agent's chat (hdc_timeline.go): the
// rail shows past five messages, a click on a marker brings that turn to
// the top, the current marker follows the scroll, and the rail keeps to
// the band above the composer as the window gets shorter.

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

const hdcTlTurnsN = 14

func hdcTimelineFixture(fx *hdcFixture) {
	var items []any
	for i := 1; i <= hdcTlTurnsN; i++ {
		at := fmt.Sprintf("2026-11-02T%02d:%02d:00Z", 8+i/12, (i*5)%60)
		items = append(items,
			map[string]any{"id": fmt.Sprintf("u%d", i), "kind": "user", "text": fmt.Sprintf("Question number %d: what does step %d change?", i, i), "time": at},
			map[string]any{"id": fmt.Sprintf("a%d", i), "kind": "assistant", "time": at,
				"text": strings.TrimSpace(strings.Repeat(fmt.Sprintf("Answer %d goes on for a while, so the chat is taller than its view.\n\n", i), 10+i%4*3))})
	}
	var chat map[string]any
	json.Unmarshal(fx.Chats["p2"], &chat)
	chat["page"] = map[string]any{"start": 0, "end": len(items), "items": items}
	fx.Chats["p2"], _ = json.Marshal(chat)
}

func hdcTimelineRun(t *testing.T, dark bool) {
	hdcE2EFixture = hdcTimelineFixture
	t.Cleanup(func() { hdcE2EFixture = nil })
	e := hdcE2ESetup(t, dark)
	tt := e.tt
	e.cur = "p2"
	tt.Frame()
	last := fmt.Sprintf("Question number %d:", hdcTlTurnsN)
	e.until(t, "p2 transcript", func() bool {
		for _, s := range tt.Texts() {
			if strings.HasPrefix(s, last) {
				return true
			}
		}
		return false
	})
	e.idle(600 * time.Millisecond)
	ps := e.a.hdcSt().panes["local:p2"]
	if ps == nil {
		t.Fatal("no pane state for p2")
	}
	scheme := "light"
	if dark {
		scheme = "dark"
	}
	if !ps.tl.shown || len(ps.tl.turns) != hdcTlTurnsN {
		t.Fatalf("rail shown=%v with %d turns; want it shown with %d", ps.tl.shown, len(ps.tl.turns), hdcTlTurnsN)
	}
	if ps.tl.cur != hdcTlTurnsN-1 {
		t.Fatalf("at the end the current turn is %d; want the last, %d", ps.tl.cur, hdcTlTurnsN-1)
	}
	r := e.a.w5().tl.track
	if r.H <= 0 || r.Y < ps.tl.band[0]-1 || r.Y+r.H > ps.tl.band[1]+1 {
		t.Fatalf("rail %+v outside its band %v", r, ps.tl.band)
	}
	marker := func(i int) (float32, float32) { return r.X + r.W/2, r.Y + 4 + float32(i)*cvTlSpacing }

	// Hover: the card previews the turn.
	x, y := marker(4)
	tt.Move(x, y)
	e.idle(300 * time.Millisecond)
	if !tt.HasText("Question number 5: what does step 5 change?") {
		t.Fatalf("hovering marker 5 shows no card; texts: %s", strings.Join(tt.Texts(), " | "))
	}
	shot(t, tt, "hdc-timeline-hover-"+scheme)

	// Click: that turn's message goes to the top of the view.
	x, y = marker(2)
	tt.ClickAt(x, y)
	e.idle(900 * time.Millisecond)
	q3, ok := tt.Find("Question number 3: what does step 3 change?")
	if !ok || q3.Y < 39 || q3.Y > 160 {
		t.Fatalf("after clicking marker 3, question 3 is at %+v (found %v); want it at the top", q3, ok)
	}
	if ps.tl.cur != 2 {
		t.Fatalf("after the jump the current turn is %d; want 2", ps.tl.cur)
	}
	tt.Move(r.X-300, r.Y)
	e.idle(300 * time.Millisecond)
	shot(t, tt, "hdc-timeline-jump-"+scheme)

	// Scrolling moves the current marker with the view.
	tt.Scroll(773, 420, 0, 1400)
	e.idle(900 * time.Millisecond)
	if ps.tl.cur == 2 {
		t.Fatalf("after scrolling the current turn is still 2")
	}
	t.Logf("after scrolling: current turn %d", ps.tl.cur)
	shot(t, tt, "hdc-timeline-scrolled-"+scheme)

	// Shorter: the rail stays in the band above the composer, or hides.
	for _, h := range []int{560, 380, 300} {
		tt.SetSize(1280, h)
		e.idle(600 * time.Millisecond)
		r = e.a.w5().tl.track
		if ps.tl.shown && (r.Y < ps.tl.band[0]-1 || r.Y+r.H > ps.tl.band[1]+1) {
			t.Fatalf("at height %d the rail %+v leaves its band %v", h, r, ps.tl.band)
		}
		t.Logf("height %d: shown=%v rail=%+v band=%v", h, ps.tl.shown, r, ps.tl.band)
		shot(t, tt, fmt.Sprintf("hdc-timeline-h%d-%s", h, scheme))
	}
}

func TestE2EHdcTimeline(t *testing.T)     { hdcTimelineRun(t, false) }
func TestE2EHdcTimelineDark(t *testing.T) { hdcTimelineRun(t, true) }
