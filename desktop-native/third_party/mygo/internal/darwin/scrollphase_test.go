//go:build darwin

package darwin

import (
	"testing"

	"github.com/egoist/mygo/internal/platform"
)

func TestScrollPhase(t *testing.T) {
	for _, c := range []struct {
		phase, momentum int
		want            platform.ScrollPhase
	}{
		{0, 0, platform.ScrollPhaseNone},    // a mouse wheel
		{1, 0, platform.ScrollPhaseBegan},   // began
		{32, 0, platform.ScrollPhaseBegan},  // may begin: fingers touch down
		{4, 0, platform.ScrollPhaseChanged}, // changed
		{2, 0, platform.ScrollPhaseChanged}, // stationary
		{8, 0, platform.ScrollPhaseEnded},
		{16, 0, platform.ScrollPhaseEnded}, // cancelled
		{0, 1, platform.ScrollPhaseMomentum},
		{0, 4, platform.ScrollPhaseMomentum},
		{0, 8, platform.ScrollPhaseMomentumEnded},
		{0, 16, platform.ScrollPhaseMomentumEnded},
	} {
		if got := scrollPhase(c.phase, c.momentum); got != c.want {
			t.Errorf("scrollPhase(%d, %d) = %d, want %d", c.phase, c.momentum, got, c.want)
		}
	}
}
