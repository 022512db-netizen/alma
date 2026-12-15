package app

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

func TestBgRunsTuckedAndPromotable(t *testing.T) {
	prev := i18n.Language()
	i18n.SetLanguage("en")
	defer i18n.SetLanguage(prev)

	a, _ := liveApp()
	now := time.Now().UTC().Format(time.RFC3339)
	dispatchMeta := json.RawMessage(`{"personalRun":{"runId":"r1","kind":"dispatch","parentThreadId":null}}`)
	herdrDispatchMeta := json.RawMessage(`{"personalRun":{"runId":"r2","kind":"inbound","parentThreadId":null}}`)
	followUpMeta := json.RawMessage(`{"personalRun":{"runId":"r3","kind":"dispatch","herdrFollowUp":true}}`)
	a.threads = []api.Thread{
		{ID: "normal", Title: "Daily chat", UpdatedAt: now},
		{ID: "disp", Title: "Nightly check", UpdatedAt: now, Metadata: dispatchMeta},
		{ID: "herdr-work", Title: "herdr · 工作", UpdatedAt: now, Metadata: herdrDispatchMeta},
		{ID: "followup", Title: "herdr · alma", UpdatedAt: now, Metadata: followUpMeta},
		{ID: "fav-disp", Title: "Pinned dispatch", UpdatedAt: now, Metadata: dispatchMeta, IsFavorited: true},
	}
	a.sidebarShown = true
	a.sbTouch()

	// All 3 sidebar modes keep non-favorited personalRun threads out of the top-level list.
	for _, mode := range []string{"chrono", "project", "gtd"} {
		a.sidebarMode = mode
		a.sbTouch()
		vis := a.sbVisible()
		if len(vis) != 2 {
			t.Fatalf("mode %s: expected 2 visible threads (normal + fav-disp), got %d", mode, len(vis))
		}
		if a.threads[vis[0]].ID != "normal" || a.threads[vis[1]].ID != "fav-disp" {
			t.Fatalf("mode %s: unexpected visible threads: %+v", mode, vis)
		}
	}

	// Background list contains the two tucked runs (not the hidden herdrFollowUp or favorited one).
	bg := a.bgRunList()
	if len(bg) != 2 || bg[0].ID != "disp" || bg[1].ID != "herdr-work" {
		t.Fatalf("bgRunList got %+v", bg)
	}

	// Footer shows "Background 2" pill; clicking opens popover showing both tucked runs,
	// and clicking one navigates to it and shows the "Background session" banner.
	a.sidebarMode = "chrono"
	a.sbTouch()
	tt := ui.NewTester(a.View, 1200, 800)
	frames := func() {
		for i := 0; i < 8; i++ {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
	}
	frames()
	if tt.HasText("Nightly check") {
		t.Fatalf("tucked dispatch thread leaked into top-level sidebar: %q", tt.Texts())
	}
	if err := tt.Click("Background 2"); err != nil {
		t.Fatalf("Background 2 pill missing: %v; %q", err, tt.Texts())
	}
	frames()
	if !tt.HasText("Nightly check") || !tt.HasText("herdr · 工作") {
		t.Fatalf("tucked runs missing from popover: %q", tt.Texts())
	}
	if err := tt.Click("Nightly check"); err != nil {
		t.Fatalf("clicking tucked run failed: %v", err)
	}
	frames()
	if a.current != "disp" {
		t.Fatalf("expected navigation to disp, got %q", a.current)
	}
	if !tt.HasText("Background session") {
		t.Fatalf("open background session banner missing: %q", tt.Texts())
	}
	// Clicking "Keep in sidebar" favorites the thread and moves it back into the main list.
	if err := tt.Click("Keep in sidebar"); err != nil {
		t.Fatalf("Keep in sidebar button missing: %v", err)
	}
	frames()
	if !a.threadByID("disp").IsFavorited {
		t.Fatal("Keep in sidebar did not favorite disp")
	}
	if len(a.bgRunList()) != 1 || len(a.sbVisible()) != 3 {
		t.Fatalf("expected disp promoted to main list: bg=%d vis=%d", len(a.bgRunList()), len(a.sbVisible()))
	}
}
