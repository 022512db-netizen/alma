//go:build e2e

package app

// Cite in herdr chat (hdc_cite.go): a sent message that opens with a
// quote shows it as Alma's cite card, found again from the text; a click
// on it lights the passage up in the reply. Quote on the passage the
// reply says twice cites the showing selected, over the composer.

import (
	"encoding/json"
	"sort"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

const hdcCiteFixture = `{"page":{"start":0,"end":4,"items":[
{"id":"u1","kind":"user","text":"Add a test for the reset broadcast.","time":"2026-11-02T09:00:00Z"},
{"id":"a1","kind":"assistant","text":"Added ` + "`isTurnTransition`" + ` coverage in ` + "`Chat.test.tsx`" + `.\n\nAll 14 tests pass.\n\nThen I reran the suite with the retry on and a cold cache.\n\nAll 14 tests pass.","time":"2026-11-02T09:01:00Z"},
{"id":"u2","kind":"user","text":"> All 14 tests pass.\n\nWhich of them covers the reset path?","time":"2026-11-02T09:02:00Z"},
{"id":"a2","kind":"assistant","text":"` + "`keeps order on reset`" + ` and ` + "`reset is not a turn end`" + `, both new in this change.","time":"2026-11-02T09:03:00Z"}
]},"queued":[],"settings":{"model":"claude-opus-5-5","effort":"medium","cwd":"/Users/me/alma","gitBranch":"main","contextTokens":12034},"home":"/Users/me"}`

func testE2EHdcCite(t *testing.T, dark bool) {
	scheme := map[bool]string{false: "light", true: "dark"}[dark]
	hdcE2EFixture = func(fx *hdcFixture) { fx.Chats["p2"] = json.RawMessage(hdcCiteFixture) }
	t.Cleanup(func() { hdcE2EFixture = nil })
	e := hdcE2ESetup(t, dark)
	e.cur = "p2"
	tt := e.tt
	tt.Frame()
	e.until(t, "the cite chat", func() bool { return tt.HasText("both new in this change") })
	tt.Move(640, 5)
	e.idle(600 * time.Millisecond)
	s := e.a.hdcSt()
	ps := s.panes[s.key]
	if ps == nil {
		t.Fatalf("no pane state for %q", s.key)
	}
	shows := func() []ui.Rect {
		rs := tt.FindAll("All 14 tests pass.")
		sort.Slice(rs, func(i, j int) bool { return rs[i].Y < rs[j].Y })
		return rs
	}

	// The sent message: its quote is the card, found in a1 from the text.
	rs := shows()
	if len(rs) != 3 {
		t.Fatalf("showings %v, want a1's two and u2's card", rs)
	}
	if tt.HasText("> All 14 tests pass.") {
		t.Error("the quote shows as Markdown, not as the card")
	}
	h := ps.citeHits["u2"]
	if h == nil || !h.listed || h.ct.MessageID != "a1" || h.occ != 0 {
		t.Fatalf("u2's cite = %+v, want a1's first showing", h)
	}
	shot(t, tt, "hdc-cite-sent-"+scheme)

	// A click on it: the passage lights up in a1.
	card := rs[2]
	tt.ClickAt(card.X+card.W/2, card.Y+card.H/2)
	e.idle(260 * time.Millisecond)
	f := ps.citeFlash
	if f == nil || f.id != "a1" || f.occ != 0 || f.start.IsZero() {
		t.Fatalf("flash = %+v, want a1's first showing playing", f)
	}
	shot(t, tt, "hdc-cite-jump-"+scheme)
	e.idle(1600 * time.Millisecond)
	if ps.citeFlash != nil {
		t.Error("the mark did not end")
	}

	// Quote on the second showing: the card over the composer is that one.
	rs = shows()
	r := rs[1]
	y := r.Y + r.H/2
	tt.Press(r.X+1, y)
	for x := r.X + 1; x < r.X+r.W-1; x += 12 {
		tt.Move(x, y)
		e.idle(16 * time.Millisecond)
	}
	tt.Move(r.X+r.W-1, y)
	tt.Release(r.X+r.W-1, y)
	e.idle(500 * time.Millisecond)
	shot(t, tt, "hdc-cite-pill-"+scheme)
	q, ok := tt.Find("Quote")
	if !ok || q.H == 0 {
		t.Fatalf("no Quote pill over the selection: %+v", s.quote)
	}
	tt.ClickAt(q.X+q.W/2, q.Y+q.H/2)
	e.idle(500 * time.Millisecond)
	d := s.draft(s.key)
	if d.cite == nil || d.cite.ct.MessageID != "a1" || d.cite.occ != 1 || d.text != "" {
		t.Fatalf("draft cite %+v text %q, want a1's second showing as a card", d.cite, d.text)
	}
	tt.Type("why twice?")
	e.idle(300 * time.Millisecond)
	if d.text != "why twice?" {
		t.Errorf("typed %q (composer not focused?)", d.text)
	}
	shot(t, tt, "hdc-cite-composer-"+scheme)
	if got, want := hdcCiteSend(d.cite.ct.Text, d.text), "> All 14 tests pass.\n\nwhy twice?"; got != want {
		t.Errorf("would send %q, want %q", got, want)
	}

	// × drops it.
	x, ok := tt.Find("Remove quote")
	if ok && x.H > 0 {
		tt.ClickAt(x.X+x.W/2, x.Y+x.H/2)
		e.idle(400 * time.Millisecond)
		if d.cite != nil {
			t.Error("Remove quote kept the cite")
		}
	}
}

func TestE2EHdcCiteLight(t *testing.T) { testE2EHdcCite(t, false) }
func TestE2EHdcCiteDark(t *testing.T)  { testE2EHdcCite(t, true) }
