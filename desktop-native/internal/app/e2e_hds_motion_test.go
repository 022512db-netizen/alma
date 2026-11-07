//go:build e2e

package app

// The herdr sidebar's motion, frame by frame: a conversation coming into a
// workspace and going. origin's rows and workspace sections are ITEMs in
// AnimatePresence mode="popLayout" with layout="position": the one coming
// fades and scales in on ENTER, the one going pops out of the flow and
// fades on LEAVE, and the rows and sections after it glide on SPRING.

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// hdsMoSnapshot is the sidebar fixture with p4 done, and with tab t6
// (pane p6, "Bench the relay") second in w1 when with is set.
func hdsMoSnapshot(with bool) map[string]any {
	s := hdsFixture("done")
	if !with {
		return s
	}
	tabs := s["tabs"].([]any)
	t6 := map[string]any{"tab_id": "t6", "workspace_id": "w1", "number": 2, "label": ""}
	s["tabs"] = append([]any{tabs[0], t6}, tabs[1:]...)
	s["panes"] = append(s["panes"].([]any), map[string]any{"pane_id": "p6", "tab_id": "t6", "workspace_id": "w1",
		"cwd": "/Users/me/code/alma", "agent": "claude", "agent_status": "idle", "terminal_title_stripped": "Bench the relay",
		"turn_title": "", "agent_session": map[string]any{"agent": "claude", "kind": "session", "value": "s-p6"}})
	s["workspaces"].([]any)[0].(map[string]any)["tab_count"] = 4
	return s
}

func TestE2EHdsMotion(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "ui-prefs.json"))
	if err := api.NewClient(base).UpdateSettings(context.Background(), map[string]any{
		"onboarding": map[string]any{"dismissed": true, "permissionsDismissed": true},
	}); err != nil {
		t.Fatal(err)
	}
	m := &hdcMoE2E{feed: make(chan any, 16)}

	// The herdr routes, with the snapshots the test feeds.
	js := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/herdr/", func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/info"):
			js(w, map[string]any{"online": true})
		case strings.HasSuffix(r.URL.Path, "/mutes"):
			js(w, map[string]any{"workspaces": []any{}, "tabs": []any{}})
		case strings.HasSuffix(r.URL.Path, "/chat"):
			id := r.URL.Query().Get("pane")
			js(w, map[string]any{"page": map[string]any{"start": 0, "end": 1, "items": []any{map[string]any{
				"id": "i-" + id, "kind": "assistant", "text": "Done.", "images": []any{}, "queued": false,
				"time": time.Now().Add(-3 * time.Hour).UTC().Format(time.RFC3339Nano),
			}}}})
		default:
			js(w, map[string]any{"result": map[string]any{}})
		}
	})
	mux.HandleFunc("/ws/herdr", func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		ctx := r.Context()
		send := func(v any) bool {
			b, _ := json.Marshal(v)
			return c.Write(ctx, websocket.MessageText, b) == nil
		}
		send(map[string]any{"type": "herdr", "online": true})
		send(map[string]any{"type": "snapshot", "snapshot": hdsMoSnapshot(false)})
		for {
			select {
			case v := <-m.feed:
				if !send(v) {
					return
				}
			case <-ctx.Done():
				return
			}
		}
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	view := func(c *ui.Context) {
		m.shown = c.Now()
		a.View(c)
	}
	tt := ui.NewTester(view, 1280, 820)
	tt.SetScale(2)
	tt.SetRefreshRate(62.5)
	a.hdsConnect(srv.URL)
	a.Connect(base)
	t.Cleanup(a.Close)
	m.hdcE2E = &hdcE2E{a: a, tt: tt, p: p}
	panes := func() int { return len(a.hdsSelected().State.Snapshot.Panes) }
	m.until(t, "herdr live", func() bool {
		sel := a.hdsSelected()
		return a.connected && sel.Store != nil && sel.State.Live && panes() == 5
	})
	if err := tt.Click("Herdr"); err != nil {
		t.Fatal(err)
	}
	tt.Move(900, 780)
	m.idle(1500 * time.Millisecond)
	shot(t, tt, "motion-hds-before")

	feed := func(what string, with bool, n int) {
		t.Helper()
		m.feed <- map[string]any{"type": "snapshot", "snapshot": hdsMoSnapshot(with)}
		m.p.until(t, what, 10*time.Second, nil, func() bool { return panes() == n })
		m.change()
	}
	item := func(going bool) moCurve {
		return func(at time.Duration) (float64, float64, float64) {
			if going {
				p := fmTween(140*time.Millisecond, fmEaseOutQuint, at)
				return 1 - p, 1 - .03*p, 0
			}
			p := fmTween(220*time.Millisecond, fmEaseOutQuint, at)
			return p, .97 + .03*p, 0
		}
	}

	// t6 comes second in w1: t2 and t3 come down, and w2's section with
	// them; t1 stands.
	row := func(s string) *moTrack { return m.track(s, moWidest) }
	r1, r2, r3, r5, r6 := row("Fix the sidebar toggle"), row("Port the store to Go"), row("Refactor the hosts list"), row("Look into flaky tests"), row("Bench the relay")
	feed("t6 in", true, 6)
	m.sample(30, r1, r2, r3, r5, r6)
	shot(t, tt, "motion-hds-added")
	moGlide(t, "row added", r2, 0, false)
	moGlide(t, "row added", r3, 0, false)
	moGlide(t, "row added", r5, 0, false)
	moPresence(t, "row added", r6, false, item(false), -1, time.Second)
	moStands(t, "row added", r1)

	// And goes: out of the flow at once, the rows after it rise back.
	r1, r2, r3, r5, r6 = row("Fix the sidebar toggle"), row("Port the store to Go"), row("Refactor the hosts list"), row("Look into flaky tests"), row("Bench the relay")
	r6.copy = true
	feed("t6 out", false, 5)
	m.sample(30, r1, r2, r3, r5, r6)
	shot(t, tt, "motion-hds-removed")
	moGlide(t, "row gone", r2, 0, false)
	moGlide(t, "row gone", r3, 0, false)
	moGlide(t, "row gone", r5, 0, false)
	moPresence(t, "row gone", r6, true, item(true), -1, 135*time.Millisecond)
	moStands(t, "row gone", r1)
}

// moStands checks a tracked box never moved.
func moStands(t *testing.T, what string, tr *moTrack) {
	t.Helper()
	for i, at := range tr.at {
		r := tr.rects[i]
		if !tr.seen[i] || math.Abs(float64(r.Y-tr.before.Y)) > .01 || math.Abs(float64(r.X-tr.before.X)) > .01 {
			t.Errorf("%s: %s moved at %v, %v→%v; want it standing", what, tr.label, at, tr.before, r)
			return
		}
	}
}
