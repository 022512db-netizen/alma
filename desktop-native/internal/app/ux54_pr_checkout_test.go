package app

import (
	"encoding/json"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

func TestUx54Parse(t *testing.T) {
	for in, want := range map[string]int{
		"42": 42, "#42": 42, " #7 ": 7,
		"https://github.com/yetone/alma/pull/1234":       1234,
		"https://github.com/yetone/alma/pull/1234/files": 1234,
		"gh pr checkout 99":                              99, "gh pr checkout #99": 99,
		"": 0, "feature/x": 0, "abc": 0,
	} {
		if got := ux54Parse(in); got != want {
			t.Errorf("%q: %d, want %d", in, got, want)
		}
	}
}

// The palette's Check out pull request… looks the PR up as it is typed,
// shows it, and Worktree checks it out and opens a chat there.
func TestUx54CheckoutUI(t *testing.T) {
	var mu sync.Mutex
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		calls = append(calls, r.Method+" "+r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/workspaces/p1/github/pr/42":
			w.Write([]byte(`{"number":42,"title":"Keep the composer's draft across thread switches","state":"OPEN","headRefName":"fix/draft-keep","baseRefName":"main","url":"https://github.com/yetone/alma/pull/42"}`))
		case r.URL.Path == "/api/workspaces/p1/github/pr/42/checkout":
			var b map[string]any
			json.NewDecoder(r.Body).Decode(&b)
			calls = append(calls, "mode "+b["mode"].(string))
			w.Write([]byte(`{"workspaceId":"w9"}`))
		case r.URL.Path == "/api/workspaces":
			w.Write([]byte(`[{"id":"p1","name":"alma","path":"/tmp/alma","showInList":true}]`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/threads" && strings.Contains(strings.Join(calls, "\n"), "mode worktree"):
			w.Write([]byte(`{"id":"t9","title":"New Chat","workspaceId":"w9","createdAt":"2026-11-15T10:00:00Z","updatedAt":"2026-11-15T10:00:00Z"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	a, _ := liveApp()
	a.client = api.NewClient(srv.URL)
	sp := func(s string) *string { return &s }
	a.sb.workspaces = []api.Workspace{{ID: "p1", Name: "alma", ShowInList: true}}
	a.threads[0].WorkspaceID = sp("p1")
	a.state("t1").data.Thread.WorkspaceID = sp("p1")
	for _, dark := range []bool{true, false} {
		a.current = "t1"
		tt := ui.NewTester(a.View, 1100, 760)
		tt.SetScale(2)
		tt.SetDark(dark)
		frames := func() {
			for i := 0; i < 20; i++ {
				tt.Advance(16 * time.Millisecond)
				tt.Frame()
			}
		}
		snap := func(name string) {
			dir := os.Getenv("UX54_SHOTS")
			if dir == "" {
				return
			}
			if dark {
				name += "-dark"
			}
			f, _ := os.Create(dir + "/" + name + ".png")
			png.Encode(f, tt.Image())
			f.Close()
		}
		frames()
		palHooks["action:checkout-pr"](a)
		frames()
		if !ux54.open || !tt.HasText("Check out pull request") {
			t.Fatalf("dialog: %v", tt.Texts())
		}
		snap("ux54-1-empty")
		ux54.ref, ux54.edited = "https://github.com/yetone/alma/pull/42", time.Now().Add(-time.Second)
		deadline := time.Now().Add(5 * time.Second)
		for !tt.HasText("Keep the composer's draft across thread switches") && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
			frames()
		}
		if !tt.HasText("#42 · fix/draft-keep → main") {
			t.Fatalf("no PR card: %v", tt.Texts())
		}
		snap("ux54-2-resolved")
		if dark {
			ux54.open = false
			frames()
			continue
		}
		b, ok := tt.Find("Worktree")
		if !ok {
			t.Fatal("no Worktree button")
		}
		tt.ClickAt(b.X+b.W/2, b.Y+b.H/2)
		deadline = time.Now().Add(5 * time.Second)
		for a.current != "t9" && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
			frames()
		}
		if ux54.open || a.current != "t9" {
			t.Fatalf("open %v current %q", ux54.open, a.current)
		}
		mu.Lock()
		got := strings.Join(calls, "\n")
		mu.Unlock()
		if !strings.Contains(got, "mode worktree") {
			t.Fatalf("calls:\n%s", got)
		}
	}
}
