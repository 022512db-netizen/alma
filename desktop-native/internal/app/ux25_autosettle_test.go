package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// Inbox threads idle past chat.autoSettleDays move to Done; the open one,
// a favorite, one given a status and recent ones stay. Off by default.
func TestUx25AutoSettle(t *testing.T) {
	a, _ := liveApp()
	now := time.Now()
	old := now.Add(-10 * 24 * time.Hour).UTC().Format(time.RFC3339)
	fresh := now.Add(-time.Hour).UTC().Format(time.RFC3339)
	todo, _ := json.Marshal(map[string]any{"gtdStatus": "todo"})
	inbox, _ := json.Marshal(map[string]any{"gtdStatus": "inbox"})
	a.threads[0].UpdatedAt = old // t1, the open one
	a.threads = append(a.threads,
		api.Thread{ID: "stale", Title: "Stale", UpdatedAt: old},
		api.Thread{ID: "inbox", Title: "Inbox", UpdatedAt: old, Metadata: inbox},
		api.Thread{ID: "fresh", Title: "Fresh", UpdatedAt: fresh},
		api.Thread{ID: "todo", Title: "Todo", UpdatedAt: old, Metadata: todo},
		api.Thread{ID: "fav", Title: "Fav", UpdatedAt: old, IsFavorited: true})
	a.goneThreads = map[string]bool{}
	a.threadsReady = true
	status := func(id string) string { return sbThreadMeta(a.threadByID(id)).GtdStatus }

	if ids := a.ux25AutoSettle(now); len(ids) != 0 {
		t.Fatalf("off by default, yet settled %v", ids)
	}
	a.settingsTree = map[string]any{"chat": map[string]any{"autoSettleDays": float64(7)}}
	ids := a.ux25AutoSettle(now)
	if len(ids) != 2 || status("stale") != "done" || status("inbox") != "done" {
		t.Fatalf("settled %v; stale %q inbox %q", ids, status("stale"), status("inbox"))
	}
	for _, id := range []string{a.current, "fresh", "fav"} {
		if status(id) == "done" {
			t.Fatalf("%s was settled", id)
		}
	}
	if status("todo") != "todo" {
		t.Fatalf("todo became %q", status("todo"))
	}
	a.settingsTree["chat"].(map[string]any)["autoSettleDays"] = float64(30)
	if ids := a.ux25AutoSettle(now); len(ids) != 0 {
		t.Fatalf("30 days settled %v", ids)
	}
}

// The setting sits in Settings → Chat.
func TestUx25AutoSettleCard(t *testing.T) {
	fxWithLang(t, "en") // restored after: a leaked language breaks later tests
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	a := New()
	a.client = api.NewClient(srv.URL)
	a.settingsTree = map[string]any{}
	a.showSettings("chat", "")
	tt := ui.NewTester(a.SettingsView, 1000, 4000)
	for i := 0; i < 30; i++ {
		time.Sleep(5 * time.Millisecond)
		tt.Advance(8 * time.Millisecond)
		tt.Frame()
	}
	if !tt.HasText("Mark inactive threads Done") {
		t.Fatalf("no auto-settle card in Settings → Chat: %q", tt.Texts())
	}
}
