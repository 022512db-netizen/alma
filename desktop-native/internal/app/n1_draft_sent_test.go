package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// The new-chat text is kept across restarts until it is sent; once it
// became a thread, the next New Chat (and the next launch) starts empty
// instead of pre-filled with the previous conversation's first message.
func TestNewChatDraftClearedOnSend(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "prefs.json"))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasPrefix(r.URL.Path, "/api/threads") {
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "t-new", "title": "New Chat"})
			return
		}
		_, _ = w.Write([]byte("{}"))
	}))
	defer srv.Close()

	a := New()
	a.cmpInit()
	a.client = api.NewClient(srv.URL)
	a.socket = &api.Socket{}
	ch := make(chan func(), 8)
	a.post = func(f func()) { ch <- f }

	// Typed into the home composer: saved for the next launch.
	if got := a.n1NewChatDraftLoad("", ""); got != "" {
		t.Fatalf("fresh prefs gave %q", got)
	}
	a.draft[""] = "first message"
	a.n1NewChatDraftSave("", "first message")
	var saved string
	if !artPrefGet(n1NewChatDraftKey, &saved) || saved != "first message" {
		t.Fatalf("draft not saved: %q", saved)
	}

	// Submit: the composer empties for the hand-off, then the thread exists.
	a.draft[""] = ""
	a.cmpCreateAndSend("first message", nil)
	select {
	case f := <-ch:
		f()
	case <-time.After(5 * time.Second):
		t.Fatal("the thread never came back")
	}
	if a.current != "t-new" {
		t.Fatalf("current = %q", a.current)
	}
	if !artPrefGet(n1NewChatDraftKey, &saved) || saved != "" {
		t.Fatalf("sent text still saved as the new-chat draft: %q", saved)
	}

	// Next launch: New Chat starts empty.
	b := New()
	if got := b.n1NewChatDraftLoad("", ""); got != "" {
		t.Fatalf("New Chat after restart pre-filled with %q", got)
	}
}
