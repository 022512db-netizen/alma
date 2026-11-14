package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// ⌘⇧↓ / ⌘⇧↑ in the model menu step to the next or previous provider's
// first model.
func TestUx17ModelSectionStep(t *testing.T) {
	m := &api.CmpModel{}
	items := []cmpModelItem{
		{header: "Favorites"}, {m: m}, // 0, sel 0
		{header: "A"}, {m: m}, {m: m}, // sel 1, 2
		{header: "B"}, {m: m}, // sel 3
	}
	var sel []int
	for i, it := range items {
		if it.m != nil {
			sel = append(sel, i)
		}
	}
	for _, tc := range []struct{ hi, d, want int }{
		{0, 1, 1}, {1, 1, 3}, {2, 1, 3}, {3, 1, 3},
		{3, -1, 1}, {2, -1, 0}, {0, -1, 0},
	} {
		if got := cmpModelSectionStep(items, sel, tc.hi, tc.d); got != tc.want {
			t.Errorf("step(%d, %d) = %d, want %d", tc.hi, tc.d, got, tc.want)
		}
	}
}
