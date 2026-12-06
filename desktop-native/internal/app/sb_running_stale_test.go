package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// The socket's generating_snapshot owns which chats run: a chat list read
// after it, whose database flag still says a finished chat is generating,
// must not put that chat back under the sidebar's Running (Discord:
// ndemonctur, Running 显示的和实际在运行的对不上). Before any snapshot,
// the list's flag is all there is, and it is used.
func TestSbRunningNotRevivedByList(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/threads" {
			http.NotFound(w, r)
			return
		}
		now := time.Now().UTC().Format(time.RFC3339)
		fmt.Fprintf(w, `[{"id":"done","title":"Finished","updatedAt":%q,"isGenerating":true},{"id":"idle","title":"Idle","updatedAt":%q}]`, now, now)
	}))
	defer srv.Close()

	a := New()
	posted := make(chan func(), 16)
	a.post = func(fn func()) { posted <- fn }
	a.client = api.NewClient(srv.URL)
	load := func() {
		t.Helper()
		a.threadsReady = false
		a.fetchThreads()
		deadline := time.After(5 * time.Second)
		for !a.threadsReady {
			select {
			case fn := <-posted:
				fn()
			case <-deadline:
				t.Fatal("the list never came")
			}
		}
	}
	snapshot := func(ids ...string) {
		data, _ := json.Marshal(map[string]any{"ids": ids})
		a.handleEvent(api.Event{Type: "generating_snapshot", Data: data})
	}

	load() // no snapshot yet: the list's flag is the only word
	if !a.generating["done"] {
		t.Fatal("before any snapshot, the list's isGenerating was ignored")
	}
	snapshot() // the socket: nothing runs
	if a.generating["done"] {
		t.Fatal("the snapshot left the finished chat running")
	}
	load() // a list read later, its flag behind the socket
	if a.generating["done"] {
		t.Fatal("a later chat list put the finished chat back under Running")
	}
	for _, r := range a.sbStatusRows() {
		if r.kind == sbStRunning {
			t.Fatalf("Running lists %q", r.t.ID)
		}
	}
}
