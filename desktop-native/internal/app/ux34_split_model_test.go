package app

import (
	"strings"
	"testing"
)

// Opening the model menu in a side chat's pane crashed Alma (Discord:
// wembyfmvp, 0.4.1438): the menu's state is the composer's, so the side
// chat's click opened it in both panes at once, and each pane's composer
// entered its own thread every frame, which closed it again.
func TestUx34SplitModelMenuOpens(t *testing.T) {
	a, tt, frames := ux34SplitSeed(t)
	frames(20)
	var btns []string
	for _, s := range tt.Texts() {
		if strings.HasPrefix(s, "Model: ") {
			btns = append(btns, s)
		}
	}
	if len(btns) == 0 {
		t.Fatalf("no model button: %q", tt.Texts())
	}
	hits := tt.FindAll(btns[0])
	if len(hits) == 0 {
		t.Fatalf("model button %q not found", btns[0])
	}
	// The rightmost one is the side chat's.
	r := hits[0]
	for _, h := range hits {
		if h.X > r.X {
			r = h
		}
	}
	t.Logf("model buttons %d, clicking %+v", len(hits), r)
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	frames(20)
	if !a.cmp.modelOpen {
		t.Fatalf("the model menu did not open")
	}
	// The seed has no models: an open menu says so (its search box's
	// placeholder is no text of the frame).
	n := len(tt.FindAll("No model found."))
	if n != 1 {
		t.Fatalf("%d model menus shown, want the side chat's alone: %q", n, tt.Texts())
	}
	if a.cmp.modelFor == a.current {
		t.Fatalf("the menu belongs to the routed pane %q", a.current)
	}
	// Close it and pick again, as a user would.
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	frames(20)
	if a.cmp.modelOpen {
		t.Fatal("a second click left the menu open")
	}
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	frames(20)
	if !a.cmp.modelOpen || len(tt.FindAll("No model found.")) != 1 {
		t.Fatal("the menu did not open again")
	}
}
