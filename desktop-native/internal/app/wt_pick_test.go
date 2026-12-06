package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// The project picker lists the chosen project's existing git worktrees
// under it (not the main one, which is the project's own row), and
// picking one makes the chat work there without creating a worktree
// (Discord: Lifesign).
func TestCmpWsExistingWorktreePick(t *testing.T) {
	var mu sync.Mutex
	var adopted []string
	created := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == "GET" && r.URL.Path == "/api/workspaces/p1/git/worktrees":
			_, _ = w.Write([]byte(`{"worktrees":[
				{"path":"/r/proj","head":"a1","branch":"main","isMain":true,"isLocked":false},
				{"path":"/r/proj-feat","head":"b2","branch":"feat-login","isMain":false,"isLocked":false},
				{"path":"/r/proj-spike","head":"c3","branch":null,"isMain":false,"isLocked":false}]}`))
		case r.Method == "POST" && r.URL.Path == "/api/workspaces/p1/git/worktrees":
			var b map[string]any
			_ = json.NewDecoder(r.Body).Decode(&b)
			mu.Lock()
			defer mu.Unlock()
			p, ok := b["existingPath"].(string)
			if !ok {
				created++ // a new worktree: what this pick must not do
				http.Error(w, `{"error":"no"}`, 500)
				return
			}
			adopted = append(adopted, p)
			_, _ = w.Write([]byte(`{"workspace":{"id":"w1","path":"` + p + `","name":"proj (feat-login)","isTemporary":false,"isWorktree":true,"parentWorkspaceId":"p1"},"worktreePath":"` + p + `","branch":"feat-login","setupResult":null}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	a := New()
	posted := make(chan func(), 16)
	a.post = func(fn func()) { posted <- fn }
	a.client = api.NewClient(srv.URL)
	ws := a.cmpWs()
	ws.list = []api.CmpWorkspace{{ID: "p1", Path: "/r/proj", Name: "proj"}, {ID: "p2", Path: "/r/other", Name: "other"}}
	ws.at = time.Now()
	home := "p1"
	ws.homeSet, ws.homeID = true, &home

	tt := ui.NewTester(func(c *ui.Context) {
		sel := a.cmpWsSelection("")
		var cur *api.CmpWorkspace
		if sel.id != "" {
			cur = a.cmpWsFind(sel.id)
		}
		ui.Column(c).Size(300, 560).Children(func() {
			a.cmpWsBody(c, a.palette(c), "", sel, cur, cur != nil, "", false)
		})
	}, 400, 600)
	pump := func(until func() bool, what string) {
		t.Helper()
		tt.Frame()
		for end := time.Now().Add(5 * time.Second); !until(); {
			select {
			case fn := <-posted:
				fn()
			case <-time.After(20 * time.Millisecond):
			}
			tt.Frame()
			if time.Now().After(end) {
				t.Fatal(what)
			}
		}
		tt.Frame()
	}

	pump(func() bool { return tt.HasText("feat-login") }, "the project's worktrees never showed")
	if !tt.HasText("/r/proj-feat") || !tt.HasText("proj-spike") || !tt.HasText("/r/proj-spike") {
		t.Fatal("a worktree row is missing its name or folder")
	}
	if tt.HasText("main") {
		t.Fatal("the main worktree is listed again under its own project")
	}

	if err := tt.Click("feat-login"); err != nil {
		t.Fatal(err)
	}
	pump(func() bool { return ws.homeID != nil && *ws.homeID == "w1" }, "picking the worktree did not choose it")
	mu.Lock()
	if created != 0 || len(adopted) != 1 || adopted[0] != "/r/proj-feat" {
		t.Fatalf("adopted %v, created %d: want the existing /r/proj-feat only", adopted, created)
	}
	mu.Unlock()
	if ws.p.open {
		t.Fatal("the card stayed open after the pick")
	}
	// The chosen worktree still lists under its project, marked chosen.
	if !tt.HasText("feat-login") || !tt.HasText("proj") {
		t.Fatal("the worktree list went away once a worktree was chosen")
	}
	if cur := a.cmpWsFind("w1"); cur == nil || !cur.IsWorktree || cmpWsTreeBase(cur) != "p1" {
		t.Fatalf("chosen workspace = %+v", cur)
	}
}

// Picking a project that has worktrees of its own keeps the card open, so
// they show under it, ready to pick; one without closes it as before
// (X: @LeptonBit: "only a new one could be made").
func TestCmpWsPickProjectShowsItsWorktrees(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == "GET" && r.URL.Path == "/api/workspaces/p1/git/worktrees":
			_, _ = w.Write([]byte(`{"worktrees":[
				{"path":"/r/proj","head":"a1","branch":"main","isMain":true,"isLocked":false},
				{"path":"/r/proj-feat","head":"b2","branch":"feat-login","isMain":false,"isLocked":false}]}`))
		case r.Method == "GET" && r.URL.Path == "/api/workspaces/p2/git/worktrees":
			_, _ = w.Write([]byte(`{"worktrees":[{"path":"/r/other","head":"d4","branch":"main","isMain":true,"isLocked":false}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	a := New()
	posted := make(chan func(), 16)
	a.post = func(fn func()) { posted <- fn }
	a.client = api.NewClient(srv.URL)
	ws := a.cmpWs()
	ws.list = []api.CmpWorkspace{{ID: "p1", Path: "/r/proj", Name: "proj"}, {ID: "p2", Path: "/r/other", Name: "other"}}
	ws.at = time.Now()
	ws.homeSet = true
	ws.p.open = true

	tt := ui.NewTester(func(c *ui.Context) {
		sel := a.cmpWsSelection("")
		var cur *api.CmpWorkspace
		if sel.id != "" {
			cur = a.cmpWsFind(sel.id)
		}
		ui.Column(c).Size(300, 560).Children(func() {
			a.cmpWsBody(c, a.palette(c), "", sel, cur, cur != nil, "", false)
		})
	}, 400, 600)
	pump := func(until func() bool, what string) {
		t.Helper()
		tt.Frame()
		for end := time.Now().Add(5 * time.Second); !until(); {
			select {
			case fn := <-posted:
				fn()
			case <-time.After(20 * time.Millisecond):
			}
			tt.Frame()
			if time.Now().After(end) {
				t.Fatal(what)
			}
		}
		tt.Frame()
	}
	hover := func(s string) {
		t.Helper()
		r, ok := tt.Find(s)
		if !ok {
			t.Fatalf("%q is not in the card", s)
		}
		tt.Move(r.X+r.W/2, r.Y+r.H/2)
	}

	hover("/r/proj")
	pump(func() bool { _, ok := ws.trees["p1"]; return ok }, "hovering the project did not read its worktrees")
	if err := tt.Click("/r/proj"); err != nil {
		t.Fatal(err)
	}
	pump(func() bool { return ws.homeID != nil && *ws.homeID == "p1" }, "the project was not chosen")
	pump(func() bool { return tt.HasText("feat-login") }, "the project's worktree did not show under it")
	if !ws.p.open {
		t.Fatal("the card closed before its worktrees could be picked")
	}

	hover("/r/other")
	pump(func() bool { _, ok := ws.trees["p2"]; return ok }, "hovering the other project did not read its worktrees")
	if err := tt.Click("/r/other"); err != nil {
		t.Fatal(err)
	}
	pump(func() bool { return ws.homeID != nil && *ws.homeID == "p2" }, "the other project was not chosen")
	if ws.p.open {
		t.Fatal("a project with no other worktrees kept the card open")
	}
}
