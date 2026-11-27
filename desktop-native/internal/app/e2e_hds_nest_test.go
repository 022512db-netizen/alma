//go:build e2e

package app

// A main chat whose agent opened three more in its tab: the three are
// listed once, indented under it, in both layouts (X: Miaouqb5l saw each
// twice, under its main chat and beside it).

import (
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

func hdsNestFixture() map[string]any {
	pane := func(id, tab, status, title string) map[string]any {
		return map[string]any{"pane_id": id, "tab_id": tab, "workspace_id": "w1", "cwd": "/Users/me/code/alma", "agent": "claude",
			"agent_status": status, "terminal_title_stripped": title, "turn_title": "",
			"agent_session": map[string]any{"agent": "claude", "kind": "session", "value": "s-" + id}}
	}
	tab := func(id string, n int) map[string]any {
		return map[string]any{"tab_id": id, "workspace_id": "w1", "number": n, "label": ""}
	}
	return map[string]any{
		"version":    "1",
		"workspaces": []any{map[string]any{"workspace_id": "w1", "label": "alma", "tab_count": 2}},
		"tabs":       []any{tab("t1", 1), tab("t2", 2)},
		"panes": []any{
			pane("p1", "t1", "idle", "Plan the release"),
			pane("p1a", "t1", "working", "Check the docs"),
			pane("p1b", "t1", "idle", "Run the tests"),
			pane("p1c", "t1", "idle", "Write the notes"),
			pane("p2", "t2", "idle", "Refactor the hosts list"),
		},
	}
}

func hdsNestHerdr(t *testing.T) string {
	t.Helper()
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
		default:
			js(w, map[string]any{})
		}
	})
	mux.HandleFunc("/ws/herdr", func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		ctx := r.Context()
		for _, v := range []any{map[string]any{"type": "herdr", "online": true}, map[string]any{"type": "snapshot", "snapshot": hdsNestFixture()}} {
			b, _ := json.Marshal(v)
			_ = c.Write(ctx, websocket.MessageText, b)
		}
		for {
			if _, _, err := c.Read(ctx); err != nil {
				return
			}
		}
	})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: mux}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	return "http://" + ln.Addr().String()
}

func TestE2EHdsNestedAgents(t *testing.T) {
	a, p, tt := hdtE2E(t, 280, 420, func(a *App, c *ui.Context, pal *theme.Palette) {
		if a.hds.reg == nil {
			return
		}
		sel := a.hdsSelected()
		ui.Column(c).Width(280).FillHeight().Background(pal.Sidebar).Children(func() {
			a.hdsHeader(c, pal, sel)
			a.hdsNav(c, pal, sel)
		})
	})
	a.post = func(fn func()) { p.post(func() { fn(); tt.Frame() }) }
	a.hdsConnect(hdsNestHerdr(t))
	for end := time.Now().Add(10 * time.Second); ; {
		hdtSettle(p, tt, 100*time.Millisecond)
		if a.hds.reg != nil {
			if sel := a.hdsSelected(); sel.State.Live && sel.State.Snapshot.FindPane("p1c") != nil {
				break
			}
		}
		if time.Now().After(end) {
			t.Fatal("herdr never sent the snapshot")
		}
	}
	hdtSettle(p, tt, 1200*time.Millisecond)
	tt.Move(270, 410)
	hdtSettle(p, tt, 300*time.Millisecond)

	check := func(layout string) {
		t.Helper()
		lead, ok := tt.Find("Plan the release")
		if !ok {
			t.Fatalf("%s: no main chat in %q", layout, tt.Texts())
		}
		count := func(s string) int {
			n := 0
			for _, x := range tt.Texts() {
				if x == s {
					n++
				}
			}
			return n
		}
		once := count("Refactor the hosts list") // a row's title and its button's label
		prev := lead.Y
		for _, kid := range []string{"Check the docs", "Run the tests", "Write the notes"} {
			if n := count(kid); n != once {
				t.Fatalf("%s: %q listed %d times, a row %d: %q", layout, kid, n, once, tt.Texts())
			}
			r, _ := tt.Find(kid)
			if r.Y <= prev || r.X < lead.X+hdsKidIndent-1 {
				t.Fatalf("%s: %q at %+v, not under the main chat at %+v", layout, kid, r, lead)
			}
			prev = r.Y
		}
		if r, _ := tt.Find("Refactor the hosts list"); r.Y < prev && r.Y > lead.Y {
			t.Fatalf("%s: another chat between the main chat and its agents", layout)
		}
	}
	// One of its agents works: the whole tab is in Working.
	check("attention")
	wk, _ := tt.Find("Working")
	st, _ := tt.Find("Settled")
	if lead, _ := tt.Find("Plan the release"); !(lead.Y > wk.Y && lead.Y < st.Y) {
		t.Fatalf("main chat at %v, not in Working (%v..%v)", lead.Y, wk.Y, st.Y)
	}
	shot(t, tt, "hds-nested-attention")

	a.hds.byWorkspace = true
	hdtSettle(p, tt, 700*time.Millisecond)
	check("by workspace")
	shot(t, tt, "hds-nested-byworkspace")
}
