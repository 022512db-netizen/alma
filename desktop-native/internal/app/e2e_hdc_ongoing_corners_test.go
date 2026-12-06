//go:build e2e

package app

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// The card's "Start a loop…" row is its last, edge to edge: under the
// pointer its fill keeps to the card's rounded bottom corners instead of
// squaring them off (the user's screenshot, 2026-12-06).
func TestE2EHdcOngoingAddRowCorners(t *testing.T) {
	now := time.Now()
	hdcE2EMux = func(mux *http.ServeMux) {
		mux.HandleFunc("/api/herdr/ongoing", func(rw http.ResponseWriter, r *http.Request) {
			rw.Header().Set("Content-Type", "application/json")
			json.NewEncoder(rw).Encode(map[string]any{"now": now.UnixMilli(), "ongoing": map[string]any{
				"p1": map[string]any{"goal": map[string]any{"objective": "Rewrite the server in Go.", "status": "active",
					"since": now.Add(-32 * time.Minute).UnixMilli(), "checks": 0}},
			}})
		})
	}
	t.Cleanup(func() { hdcE2EMux = nil })
	e := hdcE2ESetup(t, true)
	tt := e.tt
	tt.Frame()
	e.until(t, "the chip", func() bool { return tt.HasText("Goal") && tt.HasText("32m") })
	if err := tt.Click("32m"); err != nil {
		t.Fatal(err)
	}
	e.until(t, "the card", func() bool { return tt.HasText("Start a loop…") })
	e.idle(500 * time.Millisecond)
	var row ui.Rect
	for _, r := range tt.FindAll("Start a loop…") {
		if r.W > row.W {
			row = r
		}
	}
	// Outside the card's rounded corner: the hover may not reach it.
	const sc = 2 // hdcE2ESetup's scale
	at := func(x, y float32) [4]uint8 {
		c := tt.Image().RGBAAt(int(x*sc), int(y*sc))
		return [4]uint8{c.R, c.G, c.B, c.A}
	}
	cx, cy := row.X+1, row.Y+row.H-1
	mx, my := row.X+row.W/4, row.Y+row.H/2
	corner, middle := at(cx, cy), at(mx, my)
	tt.Move(row.X+row.W/2, row.Y+row.H/2)
	e.idle(300 * time.Millisecond)
	shot(t, tt, "hdc-ongoing-add-row-hover")
	if at(mx, my) == middle {
		t.Fatalf("no hover fill on the row: %v", middle)
	}
	if got := at(cx, cy); got != corner {
		t.Errorf("the hover fill squares off the card's bottom-left corner: %v → %v", corner, got)
	}
}
