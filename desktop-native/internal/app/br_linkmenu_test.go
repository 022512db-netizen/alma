package app

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

// brLinkHooks sets the link menu with recording actions.
func brLinkHooks(t *testing.T) (opened, copied *[]string) {
	var o, cp []string
	po, pc, pm, pe := brLinkOpen, brLinkCopy, ui.LinkMenu, ui.EditMenu
	t.Cleanup(func() { brLinkOpen, brLinkCopy, ui.LinkMenu, ui.EditMenu = po, pc, pm, pe })
	brLinkOpen = func(u string) { o = append(o, u) }
	brLinkCopy = func(u string) { cp = append(cp, u) }
	menusContextMenu()
	return &o, &cp
}

func TestBrLinkMenuAlone(t *testing.T) {
	opened, copied := brLinkHooks(t)
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Padding(20).Children(func() {
			ui.Link(c, "Docs", "https://example.test/docs")
			ui.Text(c, "Plain")
		})
	}, 400, 200)
	tt.Frame()
	if err := tt.RightClick("Docs"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := tt.Menu(); !slices.Equal(got, []string{"Open Link", "Copy Link"}) {
		t.Fatalf("menu on a link: %q", got)
	}
	if err := tt.ChooseMenuItem("Copy Link"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(*copied, []string{"https://example.test/docs"}) || len(*opened) != 0 {
		t.Fatalf("copy: opened=%q copied=%q", *opened, *copied)
	}
	_ = tt.RightClick("Docs")
	tt.Frame()
	if err := tt.ChooseMenuItem("Open Link"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(*opened, []string{"https://example.test/docs"}) {
		t.Fatalf("open: %q", *opened)
	}
	// Plain text that is not selectable has no menu.
	_ = tt.RightClick("Plain")
	tt.Frame()
	if got := tt.Menu(); got != nil {
		t.Fatalf("menu on plain text: %q", got)
	}
}

// A view's ContextMenu around the link keeps its items' choices.
func TestBrLinkMenuInContextMenu(t *testing.T) {
	opened, _ := brLinkHooks(t)
	renamed := 0
	tt := ui.NewTester(func(c *ui.Context) {
		row := ui.Column(c).Padding(20)
		row.Children(func() {
			ui.Link(c, "Docs", "https://example.test/row")
			ui.Text(c, "Row text")
		})
		row.ContextMenu(func(m *ui.Menu) {
			if m.Item("Rename").Chosen() {
				renamed++
			}
			m.Submenu("More", func(m *ui.Menu) {
				if m.Item("Deep").Chosen() {
					renamed += 10
				}
			})
		})
	}, 400, 200)
	tt.Frame()
	_ = tt.RightClick("Docs")
	tt.Frame()
	if got := tt.Menu(); !slices.Equal(got, []string{"Open Link", "Copy Link", "-", "Rename", "More"}) {
		t.Fatalf("menu: %q", got)
	}
	if err := tt.ChooseMenuItem("Rename"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	_ = tt.RightClick("Docs")
	tt.Frame()
	if err := tt.ChooseMenuItem("More", "Deep"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if renamed != 11 || len(*opened) != 0 {
		t.Fatalf("view items after the link's: renamed=%d opened=%q", renamed, *opened)
	}
	// Off the link, the view's menu is as it was.
	_ = tt.RightClick("Row text")
	tt.Frame()
	if got := tt.Menu(); !slices.Equal(got, []string{"Rename", "More"}) {
		t.Fatalf("menu off the link: %q", got)
	}
	_ = tt.ChooseMenuItem("Rename")
	tt.Frame()
	if renamed != 12 {
		t.Fatalf("rename off the link: %d", renamed)
	}
}

// A link inside selectable text: the link items, then the text's own.
func TestBrLinkMenuInSelectableText(t *testing.T) {
	opened, _ := brLinkHooks(t)
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Padding(20).Selectable().Children(func() {
			ui.Text(c, "Intro words").Children(func() {
				ui.Link(c, " linked", "https://example.test/in")
			})
			ui.Text(c, "Second paragraph")
		})
	}, 400, 200)
	tt.Frame()
	if err := tt.RightClick("Second paragraph"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := tt.Menu(); slices.Contains(got, "Open Link") {
		t.Fatalf("link items off the link: %q", got)
	}
	tt.CloseMenu()
	r, ok := tt.Find(" linked")
	if !ok {
		t.Fatalf("no inline link: %q", tt.Texts())
	}
	tt.RightClickAt(r.X+r.W/2, r.Y+r.H/2)
	tt.Frame()
	got := tt.Menu()
	if len(got) < 2 || got[0] != "Open Link" || got[1] != "Copy Link" {
		t.Fatalf("menu on an inline link at %v: %q (texts %q)", r, got, tt.Texts())
	}
	if err := tt.ChooseMenuItem("Open Link"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(*opened, []string{"https://example.test/in"}) {
		t.Fatalf("open: %q", *opened)
	}
}
