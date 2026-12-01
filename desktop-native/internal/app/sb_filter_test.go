package app

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// A project's menu filters its chats: never renamed, waiting on me, unread;
// ticked together they narrow, and Show all chats brings every one back
// (Discord: Been).
func TestSbProjectFilter(t *testing.T) {
	defer func(w func(*App, string) (int, int)) { sbWaitingCounts = w }(sbWaitingCounts)
	s := func(v string) *string { return &v }
	a, _ := liveApp()
	a.settingsTree = map[string]any{}
	a.sidebarMode = "project"
	a.sb.projFilter = map[string]uint8{}
	a.sb.workspaces = []api.Workspace{{ID: "p1", Name: "Website"}}
	now := time.Now().UTC()
	at := func(m int) string { return now.Add(-time.Duration(m) * time.Minute).Format(time.RFC3339) }
	renamed, _ := json.Marshal(map[string]any{"titleByUser": true})
	a.threads = append(a.threads,
		api.Thread{ID: "r", Title: "Renamed chat", WorkspaceID: s("p1"), UpdatedAt: at(1), Metadata: renamed},
		api.Thread{ID: "w", Title: "Asking chat", WorkspaceID: s("p1"), UpdatedAt: at(2)},
		api.Thread{ID: "u", Title: "Unread chat", WorkspaceID: s("p1"), UpdatedAt: at(3)},
		api.Thread{ID: "ru", Title: "Renamed unread", WorkspaceID: s("p1"), UpdatedAt: at(4), Metadata: renamed},
		api.Thread{ID: "pl", Title: "Plain chat", WorkspaceID: s("p1"), UpdatedAt: at(5)})
	a.unread["u"], a.unread["ru"] = true, true
	sbWaitingCounts = func(_ *App, id string) (int, int) {
		if id == "w" {
			return 0, 1
		}
		return 0, 0
	}
	a.sidebarShown = true
	a.sbTouch()
	tt := ui.NewTester(a.View, 1100, 760)
	tt.SetScale(2)
	frames := func() {
		for i := 0; i < 20; i++ {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
	}
	frames()
	all := []string{"Renamed chat", "Asking chat", "Unread chat", "Renamed unread", "Plain chat"}
	want := func(step string, shown ...string) {
		t.Helper()
		in := map[string]bool{}
		for _, x := range shown {
			in[x] = true
		}
		for _, x := range all {
			if tt.HasText(x) != in[x] {
				t.Fatalf("%s: %q shown=%v, want %v", step, x, tt.HasText(x), in[x])
			}
		}
	}
	want("unfiltered", all...)

	menu := func() {
		t.Helper()
		if err := tt.RightClick("Website"); err != nil {
			t.Fatal(err)
		}
		frames()
		if !tt.HasText("Filter chats") {
			t.Fatal("the project menu has no filters")
		}
	}
	menu()
	if err := tt.Click("Not renamed"); err != nil {
		t.Fatal(err)
	}
	frames()
	want("not renamed", "Asking chat", "Unread chat", "Plain chat")
	if !tt.HasText("Unread replies") {
		t.Fatal("ticking a filter closed the menu")
	}
	if err := tt.Click("Unread replies"); err != nil {
		t.Fatal(err)
	}
	frames()
	want("not renamed + unread", "Unread chat")
	revealShot(tt, "filter-menu")

	// Reading it would pull it away: the open chat stays.
	a.current = "u"
	delete(a.unread, "u")
	frames()
	want("open chat read", "Unread chat")
	a.current = ""
	frames()
	if !tt.HasText("No matching chats") {
		t.Fatal("an empty filtered project does not say so")
	}

	if err := tt.Click("Show all chats"); err != nil {
		t.Fatal(err)
	}
	frames()
	want("cleared", all...)

	menu()
	if err := tt.Click("Waiting for me"); err != nil {
		t.Fatal(err)
	}
	frames()
	want("waiting", "Asking chat")
	if a.sb.projFilter["p1"] != sbFWaiting {
		t.Fatalf("filter %b", a.sb.projFilter["p1"])
	}
}
