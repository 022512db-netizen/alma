package ui

import (
	"slices"
	"testing"
)

// An Unselectable text inside an element with a ContextMenu opens that
// menu (alma patch), while it still keeps a Selectable container's text
// menu from opening.
func TestContextMenuThroughUnselectable(t *testing.T) {
	tt := NewTester(func(c *Context) {
		Column(c).Children(func() {
			row := Row(c).Size(300, 40)
			row.ContextMenu(func(m *Menu) { m.Item("Rename") })
			row.Children(func() {
				Text(c, "row name").Unselectable()
			})
			Column(c).Selectable().Children(func() {
				Text(c, "plain chrome").Unselectable()
			})
		})
	}, 400, 300)
	tt.Frame()
	if err := tt.RightClick("row name"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if m := tt.Menu(); !slices.Equal(m, []string{"Rename"}) {
		t.Fatalf("right-click on the row's Unselectable name: menu %v, want [Rename]", m)
	}
	tt.CloseMenu()
	if err := tt.RightClick("plain chrome"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if m := tt.Menu(); m != nil {
		t.Fatalf("right-click on Unselectable text in a Selectable container: menu %v, want none", m)
	}
}
