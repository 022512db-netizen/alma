//go:build e2e

package app

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// The reasoning level chips of a custom model's options toggle, and keep
// toggling after the dialog is reopened on the saved list (Discord: 0XF4).
func TestE2EProvLevelChips(t *testing.T) {
	p := theme.Light()
	a := New()
	for _, start := range []map[string]any{
		{"reasoning": true},
		{"reasoning": true, "reasoningLevels": []any{"low", "high"}},
	} {
		d := &provOptsDlg{open: true, caps: provCopyMap(start), auto: map[string]any{"streaming": true}, priceText: map[string]string{}}
		tt := x2Tester(func(c *ui.Context) {
			ui.Column(c).Padding(20, 20).Background(p.Background).Width(560).Children(func() {
				a.provOptsCaps(c, p, d)
			})
		}, 600, 640, false)
		click := func(label string) {
			r, ok := tt.Find(label)
			if !ok {
				t.Fatalf("no %q; texts: %v", label, tt.Texts())
			}
			tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
			x2Settle(tt)
		}
		before := d.editLevels()
		click("Max")
		if got := d.editLevels(); !slices.Contains(got, "max") {
			t.Errorf("start %v: Max on → %v (was %v)", start, got, before)
		}
		click("Max")
		if got := d.editLevels(); slices.Contains(got, "max") {
			t.Errorf("start %v: Max off → %v", start, got)
		}
		click("Medium")
		on := slices.Contains(d.editLevels(), "medium")
		click("Medium")
		if slices.Contains(d.editLevels(), "medium") == on {
			t.Errorf("start %v: Medium did not toggle back: %v", start, d.editLevels())
		}
		shot(t, tt, "prov-level-chips")
	}
}
