//go:build e2e

package app

// A main chat whose agent opened three more in its tab, and a swarm's
// coordinator whose three workers are tabs of their own: each of the six is
// listed once, indented under its main chat, in both layouts (X: Miaouqb5l
// saw each twice, under its main chat and beside it). The swarm's two
// finished workers fold under one "2 finished" row, which opens them (X:
// C2hhh1992761: finished subagents filled the list); the agents a person
// opened in the main chat's tab never fold.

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
		"workspaces": []any{map[string]any{"workspace_id": "w1", "label": "alma", "tab_count": 6}},
		"tabs":       []any{tab("t1", 1), tab("t2", 2), tab("t3", 3), tab("t4", 4), tab("t5", 5), tab("t6", 6)},
		"panes": []any{
			pane("p1", "t1", "idle", "Plan the release"),
			pane("p1a", "t1", "working", "Check the docs"),
			pane("p1b", "t1", "idle", "Run the tests"),
			pane("p1c", "t1", "idle", "Write the notes"),
			pane("p2", "t2", "idle", "Refactor the hosts list"),
			pane("p3", "t3", "idle", "Lead the swarm"),
			pane("p4", "t4", "idle", "Port the server"),
			pane("p5", "t5", "working", "Port the client"),
			pane("p6", "t6", "idle", "Port the docs"),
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
		case strings.HasSuffix(r.URL.Path, "/swarms"):
			js(w, map[string]any{"swarms": []any{map[string]any{"id": "s1", "title": "Port", "coordinatorPane": "p3", "panes": []any{"p3", "p4", "p5", "p6"}}}})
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
	a, p, tt := hdtE2E(t, 280, 560, func(a *App, c *ui.Context, pal *theme.Palette) {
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
			sel := a.hdsSelected()
			if h := a.hds.swarms[hostIDOf(sel)]; sel.State.Live && sel.State.Snapshot.FindPane("p6") != nil && h != nil && len(h.teams) > 0 {
				break
			}
		}
		if time.Now().After(end) {
			t.Fatal("herdr never sent the snapshot and the swarm")
		}
	}
	hdtSettle(p, tt, 1200*time.Millisecond)
	tt.Move(270, 550)
	hdtSettle(p, tt, 300*time.Millisecond)

	count := func(s string) int {
		n := 0
		for _, x := range tt.Texts() {
			if x == s {
				n++
			}
		}
		return n
	}
	nest := func(layout, main string, kids ...string) {
		t.Helper()
		lead, ok := tt.Find(main)
		if !ok {
			t.Fatalf("%s: no %q in %q", layout, main, tt.Texts())
		}
		once := count("Refactor the hosts list") // a row's title and its button's label
		if n := count(main); n != once {
			t.Fatalf("%s: %q listed %d times, a row %d", layout, main, n, once)
		}
		prev := lead.Y
		for _, kid := range kids {
			if n := count(kid); n != once {
				t.Fatalf("%s: %q listed %d times, a row %d: %q", layout, kid, n, once, tt.Texts())
			}
			r, _ := tt.Find(kid)
			if r.Y <= prev || r.X < lead.X+hdsKidIndent-1 {
				t.Fatalf("%s: %q at %+v, not under %q at %+v", layout, kid, r, main, lead)
			}
			prev = r.Y
		}
		if r, _ := tt.Find("Refactor the hosts list"); r.Y < prev && r.Y > lead.Y {
			t.Fatalf("%s: another chat between %q and its agents", layout, main)
		}
	}
	check := func(layout string, open bool) {
		t.Helper()
		nest(layout, "Plan the release", "Check the docs", "Run the tests", "Write the notes")
		if open {
			nest(layout, "Lead the swarm", "Port the server", "Port the client", "Port the docs", "2 finished")
			return
		}
		nest(layout, "Lead the swarm", "Port the client", "2 finished")
		for _, done := range []string{"Port the server", "Port the docs"} {
			if n := count(done); n != 0 {
				t.Fatalf("%s: finished %q still listed: %q", layout, done, tt.Texts())
			}
		}
	}
	settle := func() {
		hdtSettle(p, tt, 400*time.Millisecond)
		for range 16 {
			tt.Advance(16 * time.Millisecond)
		}
	}
	toggle := func() {
		t.Helper()
		if err := tt.Click("2 finished"); err != nil {
			t.Fatal(err)
		}
		tt.Move(270, 550)
		settle()
	}
	// One agent of each works: both main chats are in Working.
	check("attention", false)
	wk, _ := tt.Find("Working")
	st, _ := tt.Find("Settled")
	for _, main := range []string{"Plan the release", "Lead the swarm"} {
		if lead, _ := tt.Find(main); !(lead.Y > wk.Y && lead.Y < st.Y) {
			t.Fatalf("%q at %v, not in Working (%v..%v)", main, lead.Y, wk.Y, st.Y)
		}
	}
	shot(t, tt, "hds-nested-attention")
	toggle()
	check("attention", true)
	shot(t, tt, "hds-nested-attention-open")

	a.hds.byWorkspace = true
	tt.Frame()
	settle()
	check("by workspace", true)
	toggle()
	check("by workspace", false)
	shot(t, tt, "hds-nested-byworkspace")

	// Manual parent collapse hides even working children under "Plan the release"
	// and shows the hidden count chip; toggling again restores them.
	if err := tt.Click("Hide sub-sessions"); err != nil {
		t.Fatalf("collapse parent: %v", err)
	}
	tt.Move(270, 550)
	settle()
	for _, hiddenKid := range []string{"Check the docs", "Run the tests", "Write the notes"} {
		if n := count(hiddenKid); n != 0 {
			t.Fatalf("collapsed parent still lists %q (%d times): %q", hiddenKid, n, tt.Texts())
		}
	}
	if err := tt.Click("Show sub-sessions"); err != nil {
		t.Fatalf("expand parent: %v", err)
	}
	tt.Move(270, 550)
	settle()
	nest("by workspace", "Plan the release", "Check the docs", "Run the tests", "Write the notes")
}

func hostIDOf(sel hdsSel) string {
	if sel.Host == nil {
		return ""
	}
	return sel.Host.ID
}
