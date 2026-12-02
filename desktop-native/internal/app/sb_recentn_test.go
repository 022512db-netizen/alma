package app

import "testing"

// Kayphoon (Discord): how many chats a project shows before "Show N
// more" is ui.projectRecentLimit, 5 when unset, clamped to 1..50.
func TestSbRecentN(t *testing.T) {
	for _, c := range []struct {
		v    any
		want int
	}{{nil, 5}, {float64(10), 10}, {float64(0), 5}, {float64(999), sbRecentMax}, {"7", 5}} {
		a := &App{settingsTree: map[string]any{"ui": map[string]any{}}}
		if c.v != nil {
			a.settingsTree["ui"].(map[string]any)["projectRecentLimit"] = c.v
		}
		if got := a.sbRecentN(); got != c.want {
			t.Errorf("projectRecentLimit=%v: got %d want %d", c.v, got, c.want)
		}
	}
	if got := (&App{}).sbRecentN(); got != 5 {
		t.Errorf("no settings: got %d", got)
	}
}
