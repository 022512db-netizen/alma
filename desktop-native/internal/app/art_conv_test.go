package app

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// artConvServer is an Alma server that records the requests the dock's
// actions make.
func artConvServer(t *testing.T) (*api.Client, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		got = append(got, r.Method+" "+r.URL.Path+" "+string(b))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, "{}")
	}))
	t.Cleanup(srv.Close)
	return api.NewClient(srv.URL), func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), got...)
	}
}

func artConvWait(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

func artConvApp(t *testing.T) *App {
	t.Helper()
	t.Setenv("ALMA_NATIVE_PREFS", t.TempDir()+"/ui-prefs.json")
	a := New()
	a.post = func(fn func()) { fn() }
	if a.ctx == nil {
		a.ctx = context.Background()
	}
	return a
}

// In an Alma thread every routed action does what it did before artConv:
// the reference token, the scratch request, the quote card, and the
// worktree cleanup all reach the thread and its server.
func TestArtConvAlmaUnchanged(t *testing.T) {
	a := artConvApp(t)
	cl, reqs := artConvServer(t)
	a.client, a.current = cl, "t1"
	if a.draft == nil {
		a.draft = map[string]string{}
	}
	s := &artState{threadID: "t1", wsID: "ws1", wsPath: "/repo"}
	x := a.artConvOf(s)
	if x.herdr() || x.hd != nil {
		t.Fatalf("an Alma thread's dock taken for a herdr chat: %+v", x)
	}
	for _, act := range []artAct{artActAnnotate, artActDeleteWorktree, artActArchiveThread} {
		if ok, why := x.supports(act); !ok {
			t.Fatalf("Alma thread can't do %d: %s", act, why)
		}
	}
	n := &api.ArtFileNode{Name: "a.go", Path: "src/a.go", Type: "file"}

	x.mention(n)
	// Alma's reference token: "@a.go" in the text, its file URI in the
	// draft's tokens (composer_refs.go).
	tokURI := ""
	for _, tk := range a.cmpRefS().toks["t1"] {
		if tk.uri == apFileURI("ws1", "src/a.go") {
			tokURI = tk.uri
		}
	}
	if d := a.draft["t1"]; !strings.Contains(d, "@a.go") || tokURI != apFileURI("ws1", "src/a.go") {
		t.Fatalf("Mention: thread draft %q, token %q", d, tokURI)
	}

	x.reference(n)
	artConvWait(t, "the scratch request", func() bool {
		for _, r := range reqs() {
			if strings.HasPrefix(r, "POST ") && strings.Contains(r, apFileURI("ws1", "src/a.go")) {
				return true
			}
		}
		return false
	})

	q := &tkQuote{filePath: "/repo/a.go", content: "package a", start: 1, end: 1}
	x.quote(q)
	if a.tk.quote != q || !a.tk.quoteFocus {
		t.Fatalf("Quote: Alma quote card %v", a.tk.quote)
	}

	if err := x.cleanupWorktree(cl, "ws1", "delete"); err != nil {
		t.Fatalf("cleanup: %v", err)
	}
	found := false
	for _, r := range reqs() {
		found = found || (strings.Contains(r, "/worktree/cleanup") && strings.Contains(r, `"delete"`))
	}
	if !found {
		t.Fatalf("Delete worktree never reached the server: %v", reqs())
	}
}

// A herdr chat's dock never deletes the worktree or archives anything,
// whatever asks: the request is refused before any client is touched.
func TestArtConvHerdrRefusesDestructive(t *testing.T) {
	a := artConvApp(t)
	cl, reqs := artConvServer(t)
	a.client, a.current = cl, ""
	s := &artState{hd: true, threadID: "hd:local:p2", wsID: "ws1", wsPath: "/repo"}
	x := a.artConvOf(s)
	if !x.herdr() {
		t.Fatal("a herdr chat's dock taken for an Alma thread")
	}
	for _, act := range []artAct{artActAnnotate, artActDeleteWorktree, artActArchiveThread} {
		if ok, why := x.supports(act); ok || why == "" {
			t.Fatalf("herdr supports %d (%v) or gives no reason (%q)", act, ok, why)
		}
	}
	for _, action := range []string{"delete", "archive"} {
		if err := x.cleanupWorktree(cl, "ws1", action); err == nil {
			t.Fatalf("%s ran for a herdr chat", action)
		}
	}
	for _, r := range reqs() {
		if strings.Contains(r, "/worktree/cleanup") {
			t.Fatalf("a herdr chat reached the server's cleanup: %s", r)
		}
	}
	if ok, _ := x.supports(artPostMergeAct("keep")); !ok {
		t.Fatal("Keep worktree is refused")
	}
}

// With its composer gone (the pane closed under the dock) an action says
// so rather than doing nothing, and never falls back to an Alma thread.
func TestArtConvHerdrGoneSaysSo(t *testing.T) {
	a := artConvApp(t)
	a.current = ""
	if a.draft == nil {
		a.draft = map[string]string{}
	}
	s := &artState{hd: true, threadID: "hd:local:gone", wsID: "ws1", wsPath: "/repo"}
	x := a.artConvOf(s)
	n := &api.ArtFileNode{Name: "a.go", Path: "a.go", Type: "file"}
	for name, run := range map[string]func(){
		"mention":   func() { x.mention(n) },
		"reference": func() { x.reference(n) },
		"quote":     func() { x.quote(&tkQuote{content: "x"}) },
		"ask":       func() { x.ask("fix it") },
		"stage":     func() { x.stage("picked", nil) },
	} {
		a.toasts = nil
		run()
		if len(a.toasts) == 0 || a.toasts[0].kind != toastError {
			t.Fatalf("%s: no error toast", name)
		}
		for k, v := range a.draft {
			if v != "" {
				t.Fatalf("%s wrote Alma draft %q: %q", name, k, v)
			}
		}
		if a.tk.quote != nil {
			t.Fatalf("%s set Alma's quote card", name)
		}
	}
}
