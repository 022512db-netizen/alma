package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// Alma's card has no Rename (it shows Alma's name, not the chat's), F2 on
// the main chat starts none, and a rename no field took up never turns
// later right clicks away (Discord: Festria — Rename on the card left
// every context menu dead until a restart).
func TestSidebarPersonalCardRename(t *testing.T) {
	a, _ := liveApp()
	now := time.Now().UTC().Format(time.RFC3339)
	a.threads = append(a.threads,
		api.Thread{ID: "main", Title: "Morning plans", UpdatedAt: now},
		api.Thread{ID: "t3", Title: "Other chat", UpdatedAt: now})
	a.sidebarShown = true
	a.sb.pers = sbPersonal{id: "main", asked: true}
	a.sbTouch()
	tt := ui.NewTester(a.View, 1200, 800)
	frames := func() {
		for i := 0; i < 3; i++ {
			tt.Advance(100 * time.Millisecond)
			tt.Frame()
		}
	}
	frames()
	card, ok := tt.Find("Alma")
	if !ok {
		t.Fatal("no Alma card")
	}
	tt.RightClickAt(card.X+card.W/2, card.Y+card.H/2)
	frames()
	if a.sb.menu == nil || a.sb.menu.threadID != "main" {
		t.Fatalf("right click on the card: menu %+v", a.sb.menu)
	}
	if tt.HasText("Rename") {
		t.Fatal("the card's menu offers Rename")
	}
	tt.Key(0, ui.KeyEscape)
	frames()

	a.current = "main"
	tt.Key(0, ui.KeyF2)
	frames()
	if a.renaming != "" {
		t.Fatalf("F2 on Alma's chat started a rename of %q", a.renaming)
	}

	// A rename of a thread no row draws, as the card's menu used to start.
	a.renaming, a.renameText = "main", "Morning plans"
	frames()
	other, ok := tt.Find("Other chat")
	if !ok {
		t.Fatal("no other chat row")
	}
	tt.RightClickAt(other.X+other.W/2, other.Y+other.H/2)
	frames()
	if a.sb.menu == nil || a.sb.menu.threadID != "t3" {
		t.Fatalf("a stale rename still blocks the menu: menu %+v renaming %q", a.sb.menu, a.renaming)
	}
	if a.renaming != "" {
		t.Fatalf("stale rename kept: %q", a.renaming)
	}
}
