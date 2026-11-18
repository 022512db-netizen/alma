package app

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// spinDeg is the angle a loading spinner on e shows: a turn every
// period, or none when the system asks to reduce motion, where the
// loader stands as a static icon (after T3Code #33795,
// motion-safe:animate-spin).
func spinDeg(e ui.Element, key any, period time.Duration) float32 {
	return e.Spin(key, period)
}
