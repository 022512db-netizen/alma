package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// The gauge's "auto-compacts at" line is where compaction really fires:
// the threshold, or window − output reserve when that is lower.
func TestCvGaugeTrigger(t *testing.T) {
	for _, c := range []struct {
		th   int
		u    *api.ContextUsage
		want int
	}{
		{80, &api.ContextUsage{ContextWindow: 116000, OutputReserve: 32000}, 72},
		{80, &api.ContextUsage{ContextWindow: 400000, OutputReserve: 32000}, 80},
		{80, &api.ContextUsage{ContextWindow: 116000}, 80}, // older server
		{-1, &api.ContextUsage{ContextWindow: 116000, OutputReserve: 32000}, -1},
		{80, nil, 80},
	} {
		if got := cvGaugeTrigger(c.th, c.u); got != c.want {
			t.Errorf("cvGaugeTrigger(%d, %+v) = %d, want %d", c.th, c.u, got, c.want)
		}
	}
}

// The ring under half full is the full muted foreground on a track a third
// as strong, in both themes: at muted-foreground/60 on a track a fifth of
// that it went unseen (Discord: xiaoyumuxi).
func TestCvGaugeRingIsVisible(t *testing.T) {
	for _, p := range []*theme.Palette{theme.Light(), theme.Dark()} {
		col := cvGaugeTier(p, 20)
		if col != p.MutedForeground {
			t.Errorf("dark=%v: ring %v, want muted foreground %v", p.Dark, col, p.MutedForeground)
		}
		if tr := cvGaugeTrack(col); float32(tr.A) < float32(col.A)*0.25 {
			t.Errorf("dark=%v: track alpha %d of %d", p.Dark, tr.A, col.A)
		}
	}
}
