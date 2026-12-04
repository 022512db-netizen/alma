//go:build e2e

package app

// The rail of a long agent session read a page at a time
// (hdc_timeline.go): every message sent in the session is on it, from
// the computer's list, though the chat has read only the last page; a
// click on one before that page reads back to it and brings it to the top.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const hdcTlPagedN = 20 // turns in the session; the latest page holds the last 4

func hdcTlPagedItems() []any {
	var items []any
	for i := 1; i <= hdcTlPagedN; i++ {
		at := fmt.Sprintf("2026-11-02T%02d:%02d:00Z", 8+i/12, (i*5)%60)
		items = append(items,
			map[string]any{"id": fmt.Sprintf("u%d", i), "kind": "user", "text": fmt.Sprintf("Paged question %d: what does step %d change?", i, i), "time": at},
			map[string]any{"id": fmt.Sprintf("a%d", i), "kind": "assistant", "time": at,
				"text": strings.TrimSpace(strings.Repeat(fmt.Sprintf("Answer %d goes on for a while, so the chat is taller than its view.\n\n", i), 10+i%4*3))})
	}
	return items
}

func hdcTimelinePagedRun(t *testing.T, oldHost bool) {
	items := hdcTlPagedItems()
	const page = 8
	pageOf := func(end int) map[string]any {
		start := max(0, end-page)
		return map[string]any{"start": start, "end": end, "items": items[start:end]}
	}
	hdcE2EFixture = func(fx *hdcFixture) {
		var chat map[string]any
		json.Unmarshal(fx.Chats["p2"], &chat)
		chat["page"] = pageOf(len(items))
		fx.Chats["p2"], _ = json.Marshal(chat)
	}
	var olderAsked atomic.Int32
	hdcE2EChatPage = func(r *http.Request) any {
		b := r.URL.Query().Get("before")
		if r.URL.Query().Get("pane") != "p2" || b == "" {
			return nil
		}
		olderAsked.Add(1)
		end, _ := strconv.Atoi(b)
		return map[string]any{"page": pageOf(end)}
	}
	var turnsAsked atomic.Int32
	if !oldHost {
		hdcE2EMux = func(mux *http.ServeMux) {
			mux.HandleFunc("/api/herdr/chat/turns", func(w http.ResponseWriter, r *http.Request) {
				turnsAsked.Add(1)
				var turns []any
				for _, x := range items {
					if m := x.(map[string]any); m["kind"] == "user" {
						turns = append(turns, map[string]any{"id": m["id"], "text": m["text"]})
					}
				}
				w.Header().Set("Content-Type", "application/json")
				json.NewEncoder(w).Encode(map[string]any{"session_id": "s", "turns": turns})
			})
		}
	}
	t.Cleanup(func() { hdcE2EFixture, hdcE2EChatPage, hdcE2EMux = nil, nil, nil })
	e := hdcE2ESetup(t, false)
	tt := e.tt
	e.cur = "p2"
	tt.Frame()
	last := fmt.Sprintf("Paged question %d:", hdcTlPagedN)
	e.until(t, "p2 transcript", func() bool { return tt.HasText(last + " what does step 20 change?") })
	e.idle(800 * time.Millisecond)
	ps := e.a.hdcSt().panes["local:p2"]
	if ps == nil {
		t.Fatal("no pane state for p2")
	}
	if oldHost {
		// An older computer has no list: the rail is the turns read, as before.
		if len(ps.tl.turns) != page/2 || ps.tl.cur != page/2-1 {
			t.Fatalf("old host: %d turns, current %d; want %d, %d", len(ps.tl.turns), ps.tl.cur, page/2, page/2-1)
		}
		return
	}
	if turnsAsked.Load() == 0 || !ps.tl.shown || len(ps.tl.turns) != hdcTlPagedN {
		t.Fatalf("rail shown=%v with %d turns (list asked %d times); want %d", ps.tl.shown, len(ps.tl.turns), turnsAsked.Load(), hdcTlPagedN)
	}
	if ps.tl.cur != hdcTlPagedN-1 {
		t.Fatalf("at the end the current turn is %d; want the last, %d", ps.tl.cur, hdcTlPagedN-1)
	}
	r := e.a.w5().tl.track
	if r.H <= 0 {
		t.Fatal("no rail track")
	}
	spacing := min(float32(cvTlSpacing), (r.H-8)/float32(hdcTlPagedN-1))
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("rail state: r=%+v spacing=%v railScroll=%v band=%v atBottom=%v winTop=%v y=%v maxY=%v pin=%d jump=%q tries=%d pages=%d where=%v loading=%v cur=%d turnIDs=%v", r, spacing, e.a.w5().tl.scroll, ps.tl.band, ps.atBottom, ps.winTop, ps.scroll.Y, ps.scroll.MaxY, ps.tl.pin, ps.tl.jump, ps.tl.tries, ps.tl.pages, ps.tl.where, olderAsked.Load(), ps.tl.cur, ps.turnIDs)
		}
	})
	// Hover a turn not read: its card shows the computer's text.
	r = e.a.w5().tl.track // the band moves with the composer
	tt.Move(r.X+r.W/2, r.Y+4+2*spacing)
	e.idle(300 * time.Millisecond)
	if !tt.HasText("Paged question 3: what does step 3 change?") {
		t.Fatalf("hovering turn 3 shows no card; texts: %s", strings.Join(tt.Texts(), " | "))
	}
	shot(t, tt, "hdc-timeline-paged-hover")
	// Click it: older pages come in until it is read, and it goes to the top.
	r = e.a.w5().tl.track
	tt.ClickAt(r.X+r.W/2, r.Y+4+2*spacing)
	tt.Move(r.X-300, r.Y) // the card goes: the text found is the chat's
	// until does not move the clock, and the glide goes by it: wait with it.
	for deadline := time.Now().Add(20 * time.Second); ; {
		e.idle(50 * time.Millisecond)
		q, ok := tt.Find("Paged question 3: what does step 3 change?")
		if ok && q.Y >= 39 && q.Y <= 160 && !ps.atBottom && !ps.scroll.Scrolling() {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("question 3 is not at the top: found %v at %v", ok, q)
		}
	}
	e.idle(600 * time.Millisecond)
	if olderAsked.Load() < 3 {
		t.Fatalf("read %d older pages; want at least 3", olderAsked.Load())
	}
	if ps.tl.cur != 2 || len(ps.tl.turns) != hdcTlPagedN {
		t.Fatalf("after the jump: current %d of %d turns; want 2 of %d", ps.tl.cur, len(ps.tl.turns), hdcTlPagedN)
	}
	tt.Move(r.X-300, r.Y)
	e.idle(300 * time.Millisecond)
	shot(t, tt, "hdc-timeline-paged-jump")
}

func TestE2EHdcTimelinePaged(t *testing.T)        { hdcTimelinePagedRun(t, false) }
func TestE2EHdcTimelinePagedOldHost(t *testing.T) { hdcTimelinePagedRun(t, true) }
