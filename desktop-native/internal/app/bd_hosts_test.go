package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// A remembered computer's boards come from its own Alma (the tunnel's
// whole-API prefix), are kept apart from this computer's, and a card's
// chat opens on that computer.
func TestBdRemoteHostBoards(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "ui-prefs.json"))
	var mu sync.Mutex
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.Method+" "+r.URL.Path)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/remote/h1/api/boards":
			_ = json.NewEncoder(w).Encode(map[string]any{"boards": []bdBoard{{ID: "b_r", Name: "On the mini", Parallel: 5}}})
		case "/remote/h1/api/boards/b_r":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"board": bdBoard{ID: "b_r", Name: "On the mini", Parallel: 5},
				"cards": []bdCard{{ID: "c1", BoardID: "b_r", Title: "Port the relay", Column: "doing", Chat: &bdChat{PaneID: "w1:p2", Status: "working"}}},
			})
		default:
			w.WriteHeader(404)
			_, _ = w.Write([]byte(`{"error":{"code":"not_found","message":"no"}}`))
		}
	}))
	defer srv.Close()
	old := bdRemoteBase
	bdRemoteBase = func(host string) string { return srv.URL + "/remote/" + host }
	defer func() { bdRemoteBase = old }()

	ch := make(chan func(), 64)
	a := New()
	defer a.cancel() // stops the remote poll
	a.post = func(fn func()) { ch <- fn }
	until := func(what string, cond func() bool) {
		t.Helper()
		deadline := time.After(5 * time.Second)
		for !cond() {
			select {
			case fn := <-ch:
				fn()
			case <-deadline:
				t.Fatalf("timed out waiting for %s", what)
			}
		}
	}

	st := a.bdUse("h1")
	if a.bdSt() != st || st.host != "h1" {
		t.Fatalf("shown boards are %q's", a.bdSt().host)
	}
	a.bdProbeOf(st)
	until("remote boards", func() bool { return st.probed && st.cardsFor == "b_r" })
	if !st.avail || len(st.boards) != 1 || st.boards[0].Name != "On the mini" {
		t.Fatalf("boards = %+v avail=%v", st.boards, st.avail)
	}
	if len(st.cards) != 1 || st.cards[0].Title != "Port the relay" {
		t.Fatalf("cards = %+v", st.cards)
	}
	if !strings.HasSuffix(st.lastKey(), ".h1") {
		t.Fatalf("last-board pref %q is not the computer's own", st.lastKey())
	}

	// This computer's board_changed is about its own boards: the remote
	// ones are not asked again for it.
	mu.Lock()
	n := len(paths)
	mu.Unlock()
	a.bdOnEvent(api.Event{Type: "board_changed", Data: json.RawMessage(`{"boardId":"b_r"}`)})
	time.Sleep(100 * time.Millisecond)
	mu.Lock()
	got := len(paths)
	mu.Unlock()
	if got != n {
		t.Fatalf("a local board_changed reached the remembered computer: %v", paths[n:])
	}

	// Back on this computer: its own (separate) boards are shown.
	if l := a.bdUse(herdr.LocalHostID); l == st || len(l.boards) != 0 {
		t.Fatalf("this computer shows the remembered computer's boards")
	}
	if a.bdUse("h1") != st {
		t.Fatal("the remembered computer's boards were not kept")
	}
}
