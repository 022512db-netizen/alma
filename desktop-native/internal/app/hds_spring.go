package app

// framer-motion's springs, physically. motion.tsx's SPRING is
// { type: 'spring', duration: 0.35, bounce: 0 }, which framer turns into a
// stiffness and damping with findSpring (motion-dom's spring/find.ts): the
// spring whose envelope falls to a thousandth of its start by the
// duration. mygo's SpringOptions.Duration reads a duration as SwiftUI
// does, the undamped period, which makes a spring about half as stiff and
// visibly slower; hdsFramerSpring gives mygo framer's own numbers.

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"
)

// hdsFramerSpring is findSpring({duration, bounce}) with no initial
// velocity and a mass of 1, as framer resolves a spring given by duration.
func hdsFramerSpring(duration time.Duration, bounce float64) ui.SpringOptions {
	const (
		safeMin    = 0.001
		minDamping = 0.05
		maxDamping = 1.0
		minDur     = 0.01
		maxDur     = 10.0
		mass       = 1.0
	)
	ratio := min(max(1-bounce, minDamping), maxDamping)
	d := min(max(duration.Seconds(), minDur), maxDur)
	var envelope, derivative func(w float64) float64
	if ratio < 1 {
		angular := func(w, r float64) float64 { return w * math.Sqrt(1-r*r) }
		envelope = func(w float64) float64 {
			decay := w * ratio
			return safeMin - decay/angular(w, ratio)*math.Exp(-decay*d)
		}
		derivative = func(w float64) float64 {
			decay := w * ratio
			delta := decay * d
			e := ratio * ratio * w * w * d
			f := math.Exp(-delta)
			g := angular(w*w, ratio)
			factor := 1.0
			if -envelope(w)+safeMin > 0 {
				factor = -1
			}
			return factor * (-e) * f / g
		}
	} else {
		envelope = func(w float64) float64 { return -safeMin + math.Exp(-w*d)*(w*d+1) }
		derivative = func(w float64) float64 { return math.Exp(-w*d) * (-w) * d * d }
	}
	// approximateRoot: rootIterations is 12, but its loop runs from 1, so
	// eleven Newton steps from 5 / duration.
	w := 5 / d
	for range 11 {
		w -= envelope(w) / derivative(w)
	}
	if math.IsNaN(w) || math.IsInf(w, 0) || w <= 0 {
		return ui.SpringOptions{Mass: 1, Stiffness: 100, Damping: 10}
	}
	k := w * w * mass
	return ui.SpringOptions{Mass: mass, Stiffness: k, Damping: ratio * 2 * math.Sqrt(mass*k)}
}
