//go:build e2e

package app

// Open Link / Copy Link (br_linkmenu.go) on a markdown link in a chat
// message, as setupContextMenu (electron/main.ts) puts them first.

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

const brLinkSeed = `{"threads": [{"id": "brlink-t", "title": "Links", "model": "fake:fake-1", "metadata": {"activePath": ["brlink-1", "brlink-2"]}, "createdAt": "2026-10-30T10:00:00.000Z", "updatedAt": "2026-10-30T10:00:20.000Z", "messages": [
 {"id": "brlink-1", "role": "user", "parts": [{"type": "text", "text": "Where are the docs?"}], "_parentId": null, "_depth": 0, "_metadata": {}, "_createdAt": "2026-10-30T10:00:00.000Z"},
 {"id": "brlink-2", "role": "assistant", "parts": [{"type": "text", "text": "Read [Alma docs](https://example.test/docs) first.\n\nNo links in this paragraph.", "state": "done"}], "_parentId": "brlink-1", "_depth": 1, "_metadata": {"model": "fake:fake-1"}, "_createdAt": "2026-10-30T10:00:02.000Z"}]}]}`

func TestE2EBrLinkMenu(t *testing.T) {
	a, p, tt, _ := msgE2EStart(t, brLinkSeed)
	defer a.Close()
	var opened, copied []string
	po, pc, pm, pe := brLinkOpen, brLinkCopy, ui.LinkMenu, ui.EditMenu
	t.Cleanup(func() { brLinkOpen, brLinkCopy, ui.LinkMenu, ui.EditMenu = po, pc, pm, pe })
	brLinkOpen = func(u string) { opened = append(opened, u) }
	brLinkCopy = func(u string) { copied = append(copied, u) }
	menusContextMenu() // SetupSystem's, which needs a running app

	a.msgUI = msgUIState{}
	a.openThread("brlink-t")
	p.until(t, "thread", 10*time.Second, tt, func() bool {
		ts := a.states["brlink-t"]
		return ts != nil && ts.data != nil && len(ts.data.Messages) == 2 && tt.HasText("Alma docs")
	})
	// The link's own text, as markdown builds it: a RichText in the Link,
	// after an object replacement character.
	const link = "\uFFFCAlma docs"
	tt.Advance(500 * time.Millisecond)
	tt.Frame()

	if err := tt.RightClick(link); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	got := tt.Menu()
	t.Logf("menu on the link: %q", got)
	if len(got) < 2 || got[0] != "Open Link" || got[1] != "Copy Link" {
		t.Fatalf("menu on a markdown link: %q", got)
	}
	shot(t, tt, "brlink-menu")
	if err := tt.ChooseMenuItem("Copy Link"); err != nil {
		t.Fatal(err)
	}
	_ = tt.RightClick(link)
	tt.Frame()
	if err := tt.ChooseMenuItem("Open Link"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(copied, []string{"https://example.test/docs"}) || !slices.Equal(opened, []string{"https://example.test/docs"}) {
		t.Fatalf("actions: opened=%q copied=%q", opened, copied)
	}
	// Off the link: no link items.
	if err := tt.RightClick("No links in this paragraph."); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := tt.Menu(); slices.Contains(got, "Open Link") {
		t.Fatalf("link items off the link: %q", got)
	}
	tt.CloseMenu()
}
