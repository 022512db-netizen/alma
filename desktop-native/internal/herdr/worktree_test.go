package herdr

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// A workspace in a git repository says so, with the worktree choice its
// computer remembers; the switch moves at once, goes back when the
// computer refuses, and a new tab asks for the worktree.
func TestWorktreeSetting(t *testing.T) {
	var mu sync.Mutex
	var puts []map[string]any
	var rpcs []map[string]any
	refuse := false
	kept := WorktreeSetting{Base: "develop"} // what the computer remembers
	mux := http.NewServeMux()
	mux.HandleFunc("/api/herdr/info", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{"online":true}`)) })
	mux.HandleFunc("/api/herdr/worktree-settings", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		puts = append(puts, body)
		no := refuse
		mu.Unlock()
		if no {
			w.WriteHeader(400)
			_, _ = w.Write([]byte(`{"error":{"message":"Not a branch name: a..b"}}`))
			return
		}
		mu.Lock()
		if v, ok := body["on"].(bool); ok {
			kept.On = v
		}
		if v, ok := body["base"].(string); ok {
			kept.Base = v
		}
		b, _ := json.Marshal(map[string]any{"workspace": body["workspace"], "on": kept.On, "base": kept.Base})
		mu.Unlock()
		_, _ = w.Write(b)
	})
	mux.HandleFunc("/api/herdr/rpc", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		rpcs = append(rpcs, body)
		mu.Unlock()
		_, _ = w.Write([]byte(`{"result":{"pane_id":"p9"}}`))
	})
	mux.HandleFunc("/ws/herdr", func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		_ = c.Write(r.Context(), websocket.MessageText, []byte(`{"type":"snapshot","snapshot":{"workspaces":[
			{"workspace_id":"w1","label":"app","git_repo":true,"worktree_setting":{"on":false,"base":"develop"}},
			{"workspace_id":"w2","label":"notes"}],"tabs":[],"panes":[]}}`))
		<-r.Context().Done()
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	s := NewStore(BackendFor(LocalHostID, srv.URL, ""))
	s.Start()
	t.Cleanup(s.Stop)
	ctx := context.Background()

	for end := time.Now().Add(5 * time.Second); s.State().Snapshot.FindWorkspace("w1") == nil; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("no snapshot")
		}
	}
	w1, w2 := *s.State().Snapshot.FindWorkspace("w1"), *s.State().Snapshot.FindWorkspace("w2")
	if !w1.GitRepo || w1.Worktree != (WorktreeSetting{On: false, Base: "develop"}) {
		t.Fatalf("w1 %+v", w1)
	}
	if w2.GitRepo || w2.Worktree != (WorktreeSetting{}) {
		t.Fatalf("w2 %+v", w2)
	}

	on := true
	got, err := s.SetWorktree(ctx, "w1", &on, nil)
	if err != nil || got != (WorktreeSetting{On: true, Base: "develop"}) {
		t.Fatalf("set on: %+v, %v", got, err)
	}
	if w := s.State().Snapshot.FindWorkspace("w1"); !w.Worktree.On || w.Worktree.Base != "develop" {
		t.Fatalf("after on %+v", w.Worktree)
	}

	refuse = true
	bad := "a..b"
	if _, err := s.SetWorktree(ctx, "w1", nil, &bad); err == nil || err.Error() != "Not a branch name: a..b" {
		t.Fatalf("refused: %v", err)
	}
	if w := s.State().Snapshot.FindWorkspace("w1"); w.Worktree != (WorktreeSetting{On: true, Base: "develop"}) {
		t.Fatalf("not put back: %+v", w.Worktree)
	}

	if _, err := s.NewAgentTab(ctx, w1, "/r/app", "", true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.NewAgentTab(ctx, w2, "/r/notes", "", false); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(puts) != 2 || puts[0]["on"] != true || puts[0]["base"] != nil || puts[1]["base"] != "a..b" || puts[1]["on"] != nil {
		t.Fatalf("puts %v", puts)
	}
	p0, _ := rpcs[0]["params"].(map[string]any)
	p1, _ := rpcs[1]["params"].(map[string]any)
	if rpcs[0]["method"] != "tab.create" || p0["worktree"] != true || p0["cwd"] != "/r/app" {
		t.Fatalf("rpc 0 %v", rpcs[0])
	}
	if _, ok := p1["worktree"]; ok {
		t.Fatalf("rpc 1 asked for a worktree: %v", rpcs[1])
	}
}
