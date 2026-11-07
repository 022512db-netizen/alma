package app

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"
)

// e2SmoothScroll is Chromium's programmatic smooth scroll (behavior:
// 'smooth'): ease-in-out, longer for longer distances, as cz_jump.go's
// glide. A ui.Smooth spring never got under way in the Team list.
func e2SmoothScroll(d float32) ui.Animation {
	dist := math.Abs(float64(d))
	dur := time.Duration(min(700, max(150, 12*math.Sqrt(dist)))) * time.Millisecond
	return ui.Animation{Duration: dur, Ease: ui.EaseInOut}
}
