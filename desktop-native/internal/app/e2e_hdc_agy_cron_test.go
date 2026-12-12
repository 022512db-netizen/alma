//go:build e2e

package app

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

// An agy chat at rest with a cron job waiting: its row in the sidebar
// keeps the loop's mark and the job's next run, not a bare Idle
// (X: @Orz_C, "agy没在工作但挂着cron的状态").
func TestE2EHdcAgyCron(t *testing.T) {
	now := time.Now()
	next := time.Date(now.Year(), now.Month(), now.Day()+1, 10, 0, 0, 0, time.Local).UnixMilli()
	hdcE2ESnapshot = func(s string) string {
		var snap map[string]any
		if err := json.Unmarshal([]byte(s), &snap); err != nil {
			t.Fatal(err)
		}
		for _, p := range snap["panes"].([]any) {
			if p := p.(map[string]any); p["pane_id"] == "p2" {
				p["agent"] = "agy"
				p["agent_session"] = map[string]any{"agent": "agy", "kind": "id", "value": "25216fba-2ab0-4471-8a6d-f98c22283703"}
			}
		}
		b, _ := json.Marshal(snap)
		return string(b)
	}
	hdcE2EMux = func(mux *http.ServeMux) {
		mux.HandleFunc("/api/herdr/ongoing", func(rw http.ResponseWriter, r *http.Request) {
			rw.Header().Set("Content-Type", "application/json")
			json.NewEncoder(rw).Encode(map[string]any{"now": now.UnixMilli(), "ongoing": map[string]any{
				"p2": map[string]any{"goal": nil, "loop": map[string]any{"prompt": "Summarize yesterday's commits", "every": nil, "cron": "0 10 * * *", "next": next, "runs": 3, "since": now.Add(-72 * time.Hour).UnixMilli(), "last": nil}},
			}})
		})
	}
	t.Cleanup(func() { hdcE2EMux, hdcE2ESnapshot = nil, nil })
	e := hdcE2ESetup(t, false)
	tt := e.tt
	tt.Frame()
	e.until(t, "the agy row's next run", func() bool { return len(tt.FindAll(hdOgClock(next, now))) > 0 })
	if !strings.Contains(strings.Join(tt.Texts(), "|"), hdOgClock(next, now)) {
		t.Fatalf("texts: %s", strings.Join(tt.Texts(), " | "))
	}
	shot(t, tt, "hdc-agy-cron")
}
