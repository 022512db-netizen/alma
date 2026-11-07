//go:build e2e

package app

import (
	"encoding/json"
	"net/http"
	"time"
)

// The Usage tab's shots. The Electron reference's server had answered
// one chat turn before Settings opened (Messages 1, "1 unpriced": the
// fake model has no price), so this sends one message through the fake
// LLM first, waits for the server to count it and shoots the tab again
// as s-31. The heatmap is the year up to the server's today: shots match
// the references only when both are taken on the same day.

// usSE2EMessages asks the server how many messages it counted. It
// alternates the period, as the stats endpoint caches its last query for
// a minute: an answer from before the turn would stay otherwise, and the
// page's own 'month' query stays uncached.
func usSE2EMessages(base string, i int) float64 {
	period := "all"
	if i%2 == 1 {
		period = "year"
	}
	resp, err := http.Get(base + "/api/usage/stats?period=" + period)
	if err != nil {
		return 0
	}
	defer resp.Body.Close()
	var out struct {
		Summary struct {
			MessageCount float64 `json:"messageCount"`
		} `json:"summary"`
	}
	if json.NewDecoder(resp.Body).Decode(&out) != nil {
		return 0
	}
	return out.Summary.MessageCount
}

func init() {
	g6Extras["usage"] = func(x *g6Ctx) {
		a, tt := x.a, x.tt
		a.send("Say hi")
		end := time.Now().Add(30 * time.Second)
		for i := 0; usSE2EMessages(x.base, i) < 1; i++ {
			if time.Now().After(end) {
				x.t.Fatal("usage: the server never counted the message")
			}
			x.settle(300 * time.Millisecond)
		}
		// The page fetches again, as opening the tab afresh does.
		delete(a.sw.pages, "usage")
		tt.Move(1, 1)
		x.settle(2 * time.Second)
		x.shot("s-31")

		// The period Select, open.
		tt.ClickAt(870, 84)
		x.settle(500 * time.Millisecond)
		x.shot("u-select")
		tt.ClickAt(870, 84)
		tt.Move(1, 1)
		x.settle(500 * time.Millisecond)

		// A heatmap day's tooltip (2026-10-16 in the reference).
		tt.Move(876.75, 526)
		x.settle(500 * time.Millisecond)
		x.shot("u-heat-tip")
		tt.Move(1, 1)
		x.settle(500 * time.Millisecond)

		// The page scrolled down.
		scroll := func(dy float32) {
			tt.Scroll(225, 400, 0, dy)
			tt.Move(1, 1)
			x.settle(2500 * time.Millisecond) // the overlay scrollbar fades
		}
		for _, n := range []string{"u-scroll-300", "u-scroll-600", "u-scroll-900"} {
			scroll(300)
			x.shot(n)
		}
		scroll(1100)
		x.shot("u-scroll-2000")

		// The cost chart's tooltip, scrolled 300 down.
		scroll(-5000)
		scroll(300)
		tt.Move(596.5, 588.7)
		x.settle(500 * time.Millisecond)
		x.shot("u-chart-tip")
		tt.Move(1, 1)
		x.settle(500 * time.Millisecond)

		// The table's unpriced cost: its tooltip and the row's hover.
		scroll(5000)
		tt.Move(915.5, 631.8)
		x.settle(700 * time.Millisecond)
		x.shot("u-cost-tip")
		tt.Move(1, 1)
		x.settle(300 * time.Millisecond)
	}
}
