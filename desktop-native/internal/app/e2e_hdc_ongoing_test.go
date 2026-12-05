//go:build e2e

package app

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

// A herdr chat's goal and loop: the chip by the branch, its card, the
// sidebar's mark, and the composer's editor sending the agent's own
// command (the user: "Herd Chat应该有一个入口，或者有个地方统一的观看这个
// Chat的goal是什么，或者loop是什么").
func TestE2EHdcOngoing(t *testing.T) {
	now := time.Now()
	ms := func(d time.Duration) int64 { return now.Add(d).UnixMilli() }
	hdcE2EMux = func(mux *http.ServeMux) {
		mux.HandleFunc("/api/herdr/ongoing", func(rw http.ResponseWriter, r *http.Request) {
			rw.Header().Set("Content-Type", "application/json")
			json.NewEncoder(rw).Encode(map[string]any{"now": now.UnixMilli(), "ongoing": map[string]any{
				"p1": map[string]any{
					"goal": map[string]any{"objective": "All tests in desktop-native pass and CI on #812 is green.", "status": "active",
						"since": ms(-32 * time.Minute), "at": ms(-3 * time.Minute), "checks": 3,
						"last": map[string]any{"at": ms(-3 * time.Minute), "met": false, "reason": "Not yet: TestE2ETkComposer still fails on CI; the fix is pushed and the run is queued."},
						"earlier": []any{
							map[string]any{"at": ms(-14 * time.Minute), "met": false, "reason": "Two failures left, both in internal/app."},
							map[string]any{"at": ms(-25 * time.Minute), "met": false, "reason": "Five tests fail on CI."},
						}},
					"loop": map[string]any{"prompt": "/babysit-prs", "every": 1800, "cron": nil, "next": ms(9 * time.Minute), "runs": 4, "since": ms(-80 * time.Minute), "last": ms(-21 * time.Minute)},
				},
				"p2": map[string]any{"goal": nil, "loop": map[string]any{"prompt": "check the deploy", "every": 600, "next": ms(4 * time.Minute), "runs": 2, "since": ms(-20 * time.Minute)}},
			}})
		})
	}
	var mu sync.Mutex
	var prompts []string
	hdcE2ERPC = func(method string, params map[string]any) {
		if method == "agent.prompt" {
			s, _ := params["text"].(string)
			mu.Lock()
			prompts = append(prompts, s)
			mu.Unlock()
		}
	}
	t.Cleanup(func() { hdcE2EMux, hdcE2ERPC = nil, nil })
	sent := func(want string) func() bool {
		return func() bool {
			mu.Lock()
			defer mu.Unlock()
			for _, p := range prompts {
				if p == want {
					return true
				}
			}
			return false
		}
	}
	e := hdcE2ESetup(t, false)
	a, tt := e.a, e.tt
	tt.Frame()
	e.until(t, "the chip", func() bool { return tt.HasText("Goal") && tt.HasText("32m") })
	e.until(t, "p2's row mark", func() bool { return len(tt.FindAll(hdOgClock(ms(4*time.Minute), now))) > 0 })
	shot(t, tt, "hdc-ongoing-chip")

	if err := tt.Click("32m"); err != nil {
		t.Fatalf("%v; texts: %s", err, strings.Join(tt.Texts(), " | "))
	}
	e.until(t, "the card", func() bool { return tt.HasText("/babysit-prs") && tt.HasText("Clear goal") && tt.HasText("Stop loop") })
	e.idle(500 * time.Millisecond)
	shot(t, tt, "hdc-ongoing-card")
	if err := tt.Click("2 earlier checks"); err != nil {
		t.Fatal(err)
	}
	e.until(t, "the earlier checks", func() bool { return tt.HasText("Five tests fail on CI.") })
	shot(t, tt, "hdc-ongoing-card-earlier")
	if err := tt.Click("Stop loop"); err != nil {
		t.Fatal(err)
	}
	e.p.until(t, "the stop sent", 10*time.Second, tt, sent(hdOgStopLoop))

	// The composer's target: a goal typed and sent as /goal.
	e.idle(500 * time.Millisecond)
	if err := tt.Click("Goal or loop…"); err != nil {
		t.Fatalf("%v; texts: %s", err, strings.Join(tt.Texts(), " | "))
	}
	e.until(t, "the editor", func() bool { return tt.HasText("Set goal") })
	tt.Type("lint is clean")
	e.until(t, "the hint", func() bool { return tt.HasText("/goal lint is clean") })
	shot(t, tt, "hdc-ongoing-editor-goal")
	if err := tt.Click("Loop"); err != nil {
		t.Fatal(err)
	}
	e.until(t, "the loop hint", func() bool { return tt.HasText("/loop 30m lint is clean") })
	shot(t, tt, "hdc-ongoing-editor-loop")
	// The editor's segment, not the header chip's "Goal": the lowest one.
	goals := tt.FindAll("Goal")
	if len(goals) < 2 {
		t.Fatalf("Goal segment not found: %v", goals)
	}
	g := goals[0]
	for _, r := range goals {
		if r.Y > g.Y {
			g = r
		}
	}
	tt.ClickAt(g.X+g.W/2, g.Y+g.H/2)
	e.until(t, "back to goal", func() bool { return tt.HasText("/goal lint is clean") })
	if err := tt.Click("Set goal"); err != nil {
		t.Fatal(err)
	}
	e.p.until(t, "the goal sent", 10*time.Second, tt, sent("/goal lint is clean"))
	_ = a
}
