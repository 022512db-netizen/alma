//go:build e2e

package app

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// TestE2EPersonalName: the personal agent's main conversation, titled
// "个人助手" by its first turn, is Alma's card in the sidebar and goes by
// "Alma" in the title bar (sidebar hidden) and the window title, against
// the real server.
func TestE2EPersonalName(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	prev := i18n.Language()
	i18n.SetLanguage("zh")
	defer i18n.SetLanguage(prev)
	ctx := context.Background()
	c := api.NewClient(base)
	main, err := c.CreateThread(ctx, map[string]any{"title": "个人助手"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.SetPersonalMainThread(ctx, main.ID); err != nil {
		t.Fatal(err)
	}
	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	a.sidebarShown = true
	tt := ui.NewTester(a.View, 1100, 720)
	tt.SetScale(2)
	a.Connect(base)
	defer a.Close()
	p.until(t, "the main thread", 30*time.Second, tt, func() bool {
		return a.connected && a.sb.pers.id == main.ID && a.threadByID(main.ID) != nil
	})
	a.navigate(main.ID)
	settle := func() {
		end := time.Now().Add(800 * time.Millisecond)
		p.until(t, "settle", 5*time.Second, tt, func() bool {
			tt.Advance(8 * time.Millisecond)
			return time.Now().After(end)
		})
	}
	settle()
	shot(t, tt, "persname-sidebar")
	if tt.HasText("个人助手") || !tt.HasText("Alma") {
		t.Fatalf("sidebar shown: texts %q", strings.Join(tt.Texts(), " | "))
	}
	a.sidebarShown = false
	settle()
	shot(t, tt, "persname-hidden")
	if tt.HasText("个人助手") || !tt.HasText("Alma") {
		t.Fatalf("sidebar hidden: texts %q", strings.Join(tt.Texts(), " | "))
	}
	if got := a.ux22WindowTitle(); got != "Alma" {
		t.Fatalf("window title %q", got)
	}
}
