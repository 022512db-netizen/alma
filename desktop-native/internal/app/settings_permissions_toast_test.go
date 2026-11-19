package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// "Permissions granted" is said when the last one is granted, not every
// time the page opens with everything already granted (Discord: Lifesign).
func TestPermToastOnlyOnGrant(t *testing.T) {
	a, _ := findSeed(1)
	p := theme.Light()
	granted := true
	st := &permState{}
	probe := func() {
		d := permPlatform{platform: "darwin", supported: true, items: []permItem{
			{key: "accessibility", granted: granted, required: true},
		}}
		st.data = &d
	}
	toasts := func() int {
		n := 0
		for _, it := range a.toasts {
			if it.title == "Permissions granted" {
				n++
			}
		}
		return n
	}
	mount := &permMount{}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Children(func() { a.permChecklist(c, p, st, mount) })
	}, 600, 400)

	probe()
	tt.Frame()
	tt.Frame()
	if n := toasts(); n != 0 {
		t.Fatalf("opening the page with everything granted toasted %d times", n)
	}

	// A fresh mount that sees it missing, then granted: one toast.
	mount = &permMount{}
	granted = false
	probe()
	tt.Frame()
	granted = true
	probe()
	tt.Frame()
	tt.Frame()
	if n := toasts(); n != 1 {
		t.Fatalf("granting the last permission toasted %d times, want 1", n)
	}
}
