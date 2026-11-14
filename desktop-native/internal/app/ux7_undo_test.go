package app

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// A delete waits out its toast: Undo brings the thread back with nothing
// sent; otherwise the delete goes out when the toast leaves. A burst of
// deletes shares one toast.
func TestUx7UndoDelete(t *testing.T) {
	op := ux7Poll
	ux7Poll = 10 * time.Millisecond
	t.Cleanup(func() { ux7Poll = op })
	var mu sync.Mutex
	var deleted []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		if r.Method == http.MethodDelete {
			mu.Lock()
			deleted = append(deleted, r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:])
			mu.Unlock()
			w.Write([]byte(`{}`))
			return
		}
		w.Write([]byte(`[]`))
	}))
	defer srv.Close()
	a, posted := watchApp(t, srv)
	a.goneThreads = map[string]bool{}
	a.threads = []api.Thread{{ID: "a", Title: "Alpha"}, {ID: "b", Title: "Beta"}, {ID: "c", Title: "Gamma"}}
	a.current = "a"

	a.deleteThread("a")
	if a.threadByID("a") != nil || a.current != "" {
		t.Fatal("not hidden at once")
	}
	if len(a.toasts) != 1 || a.toasts[0].title != "Thread deleted" || a.toasts[0].desc != "Alpha" || a.toasts[0].action != "Undo" {
		t.Fatalf("toast %+v", a.toasts)
	}
	drain(posted, 60*time.Millisecond, nil)
	a.toasts[0].onAction()
	drain(posted, 60*time.Millisecond, nil)
	mu.Lock()
	if len(deleted) != 0 {
		t.Fatalf("Undo still deleted %v", deleted)
	}
	mu.Unlock()
	if a.goneThreads["a"] {
		t.Fatal("Undo left the tombstone")
	}

	// A batch: one toast, then both go when it leaves, their drafts with
	// them; a kept thread's draft stays.
	a.draft = map[string]string{"b": "half a thought", "a": "keep me"}
	d := a.uxDrafts()
	d.all["b"] = uxDraft{Text: "half a thought"}
	d.all["a"] = uxDraft{Text: "keep me"}
	a.toasts = nil
	a.deleteThread("b")
	a.deleteThread("c")
	if len(a.toasts) != 1 || a.toasts[0].title != "2 threads deleted" {
		t.Fatalf("batch toast %+v", a.toasts)
	}
	drain(posted, 40*time.Millisecond, nil)
	mu.Lock()
	if len(deleted) != 0 {
		t.Fatalf("deleted before the toast left: %v", deleted)
	}
	mu.Unlock()
	a.toasts[0].removed = time.Now()
	drain(posted, 300*time.Millisecond, func() bool { mu.Lock(); defer mu.Unlock(); return len(deleted) == 2 })
	if _, ok := a.draft["b"]; ok || d.all["b"].Text != "" || a.draft["a"] != "keep me" || d.all["a"].Text != "keep me" {
		t.Fatalf("drafts after delete: %v %v", a.draft, d.all)
	}
	mu.Lock()
	defer mu.Unlock()
	if strings.Join(deleted, ",") != "b,c" {
		t.Fatalf("deleted %v", deleted)
	}
}
