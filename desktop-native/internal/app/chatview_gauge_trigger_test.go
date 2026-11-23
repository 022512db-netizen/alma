package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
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
