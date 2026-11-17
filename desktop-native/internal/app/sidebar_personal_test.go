package app

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// Alma's own conversation (the personal agent's main thread) is a card
// above the chats in the Simple, Projects and GTD sidebars, and not a row
// among them; a click on it opens it. Without a main thread the list is
// as it was.
func TestSidebarPersonalCard(t *testing.T) {
	for _, mode := range []string{"", "project", "gtd"} {
		a, _ := liveApp()
		now := time.Now().UTC().Format(time.RFC3339)
		a.threads = append(a.threads,
			api.Thread{ID: "main", Title: "Morning plans", UpdatedAt: now},
			api.Thread{ID: "t3", Title: "Other chat", UpdatedAt: now})
		a.sidebarMode = mode
		a.sidebarShown = true
		a.sb.pers = sbPersonal{id: "main", asked: true}
		a.sbTouch()
		tt := ui.NewTester(a.View, 1200, 800)
		for i := 0; i < 3; i++ {
			tt.Frame()
		}
		card, ok := tt.Find("Alma")
		if !ok {
			t.Fatalf("mode %q: no Alma card", mode)
		}
		for _, i := range a.sbVisible() {
			if a.threads[i].ID == "main" {
				t.Fatalf("mode %q: the main thread is still among the chats", mode)
			}
		}
		if n := len(a.sbVisible()); n != 2 {
			t.Fatalf("mode %q: %d chats under the card, want 2", mode, n)
		}
		if mode != "gtd" { // GTD's Inbox starts folded
			if tt.HasText("Morning plans") {
				t.Fatalf("mode %q: the main thread is still a row", mode)
			}
			other, ok := tt.Find("Other chat")
			if !ok {
				t.Fatalf("mode %q: the other chats are gone", mode)
			}
			if card.Y >= other.Y {
				t.Fatalf("mode %q: the card (y %.1f) is not above the chats (y %.1f)", mode, card.Y, other.Y)
			}
		}
		tt.ClickAt(card.X+card.W/2, card.Y+card.H/2)
		tt.Frame()
		if a.current != "main" {
			t.Fatalf("mode %q: clicking the card opened %q", mode, a.current)
		}

		a.sb.pers.id = ""
		a.sbTouch()
		tt.Frame()
		tt.Frame()
		if _, ok := tt.Find("Alma"); ok {
			t.Fatalf("mode %q: a card without a main thread", mode)
		}
		if n := len(a.sbVisible()); n != 3 {
			t.Fatalf("mode %q: without a main thread %d chats, want 3", mode, n)
		}
		if mode != "gtd" && !tt.HasText("Morning plans") {
			t.Fatalf("mode %q: without a main thread its chat is no row", mode)
		}
	}
}

// TestSidebarPersonalShots writes the card in each sidebar, light and
// dark, into $ALMA_SIDEBAR_SHOTS (for design review); without it the
// test only draws them.
func TestSidebarPersonalShots(t *testing.T) {
	dir := os.Getenv("ALMA_SIDEBAR_SHOTS")
	prev := i18n.Language()
	i18n.SetLanguage("en")
	defer i18n.SetLanguage(prev)
	for _, theme := range []string{"light", "dark"} {
		for _, mode := range []string{"", "project", "gtd"} {
			a, _ := liveApp()
			now := time.Now().UTC().Format(time.RFC3339)
			a.threads = append(a.threads, api.Thread{ID: "main", Title: "Morning plans", UpdatedAt: now})
			for _, title := range []string{"Fix the login redirect", "Weekly report draft", "Trip to Kyoto", "Refactor the parser", "Read: CRDT papers"} {
				a.threads = append(a.threads, api.Thread{ID: title, Title: title, UpdatedAt: now})
			}
			a.unread = map[string]bool{"main": true}
			a.sidebarMode = mode
			a.sidebarShown = true
			a.sb.pers = sbPersonal{id: "main", asked: true}
			a.settingsTree = map[string]any{"general": map[string]any{"theme": theme}}
			a.themeSetting = theme
			a.sbTouch()
			tt := ui.NewTester(a.View, 1100, 720)
			tt.SetScale(2)
			tt.SetDark(theme == "dark")
			for i := 0; i < 40; i++ {
				tt.Advance(8 * time.Millisecond)
				tt.Frame()
			}
			if dir == "" {
				continue
			}
			var buf bytes.Buffer
			if err := png.Encode(&buf, tt.Image()); err != nil {
				t.Fatal(err)
			}
			name := mode
			if name == "" {
				name = "simple"
			}
			if err := os.WriteFile(filepath.Join(dir, "personal-"+name+"-"+theme+".png"), buf.Bytes(), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
}
