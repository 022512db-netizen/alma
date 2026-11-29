package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// A file's tile shows its name: a line height given in points instead of as a
// multiple once pushed the name out of the tile's clip.
func TestBdFileSlotShowsName(t *testing.T) {
	p := theme.Light()
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Row(c).Padding(20).Children(func() {
			bdFileSlot(c, p, "a", 56, false, nil, "upload-spec.pdf", 634, false, func() {}, nil)
		})
	}, 600, 200)
	tt.Frame()
	for _, s := range []string{"upload-spec.pdf", "634 B"} {
		r, ok := tt.Find(s)
		if !ok || r.W < 10 || r.H < 8 || r.Y < 20 || r.Y+r.H > 76 {
			t.Errorf("%s at %+v, want inside the 56pt tile", s, r)
		}
	}
}
