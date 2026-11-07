package app

// A presence item's framer variants, as one spec: initial (opacity 0, a
// scale and a y) → animate on a spring (MORPH) or a tween (ENTER), then
// exit to opacity 0, a scale and a y over a tween. framer runs every value
// of a transition on the same curve, so one progress value drives them
// all; a spring's opacity overshoots and is clamped, as framer's alpha is.

import (
	"time"

	"github.com/egoist/mygo/ui"
)

type (
	hdcMoInK     struct{}
	hdcMoOutK    struct{}
	hdcMoStK     struct{}
	hdcQueuedStK struct{}
)

// hdcMo is the variants: from scale S0 and y Y0 at opacity 0, in on Spring
// (when set) after Delay, or over InD along InEase; out to scale S1 and y
// Y1 at opacity 0 over OutD along OutEase.
type hdcMo struct {
	S0, Y0  float32
	Spring  *ui.SpringOptions
	Delay   time.Duration
	InD     time.Duration
	InEase  ui.Easing
	S1, Y1  float32
	OutD    time.Duration
	OutEase ui.Easing
}

var (
	// hdcMoItem is motion.tsx's ITEM.
	hdcMoItem = hdcMo{S0: .97, InD: hdcEnterD, InEase: hdcEaseOut, S1: .97, OutD: hdcLeaveD, OutEase: hdcEaseOut}
	// hdcMoRise is motion.tsx's RISE.
	hdcMoRise = hdcMo{S0: 1, Y0: 8, InD: hdcEnterD, InEase: hdcEaseOut, S1: 1, Y1: 4, OutD: hdcLeaveD, OutEase: hdcEaseOut}
	// hdcMoTile is the composer's attachment tile: ITEM's timing, from and
	// to scale .9.
	hdcMoTile = hdcMo{S0: .9, InD: hdcEnterD, InEase: hdcEaseOut, S1: .9, OutD: hdcLeaveD, OutEase: hdcEaseOut}
	// hdcMoPill is SubagentPill: in on MORPH from scale .4, out over LEAVE.
	hdcMoPill = hdcMo{S0: .4, Spring: &hdcMorph, S1: .4, OutD: hdcLeaveD, OutEase: hdcEaseOut}
	// hdcMoCard is SubagentList's card: in on MORPH from scale .2, out over
	// 0.2s along ENTER's ease.
	hdcMoCard = hdcMo{S0: .2, Spring: &hdcMorph, S1: .2, OutD: 200 * time.Millisecond, OutEase: hdcEaseOut}
)

// hdcMoRow is a subagent row: y 8 and scale .97 in on MORPH, delayed by
// its index; out to scale .97 over 0.18s easeOut.
func hdcMoRow(index int) hdcMo {
	d := 50*time.Millisecond + time.Duration(min(index, 6))*35*time.Millisecond
	return hdcMo{S0: .97, Y0: 8, Spring: &hdcMorph, Delay: d, S1: .97, OutD: 180 * time.Millisecond, OutEase: hdcFramerEaseOut}
}

// hdcMoPlay plays m on e: its entrance the first frame e is built and not
// held (laid out of sight to be measured), its exit while leaving. animate
// false shows it at once (AnimatePresence initial={false}).
func hdcMoPlay(e ui.Element, m hdcMo, leaving, held, animate bool) {
	first := ui.Local(e, hdcMoStK{}, func() bool { return true })
	if held {
		return
	}
	if *first {
		*first = false
		e.Jump(hdcMoInK{}, 1-boolf(animate))
		e.Jump(hdcMoOutK{}, 0)
	}
	var in float32
	if m.Spring != nil {
		in = e.AnimateTo(hdcMoInK{}, 1, ui.Animation{Spring: *m.Spring, Delay: m.Delay})
	} else {
		in = e.AnimateTo(hdcMoInK{}, 1, ui.Animation{Duration: m.InD, Ease: m.InEase, Delay: m.Delay})
	}
	out := e.AnimateWith(hdcMoOutK{}, boolf(leaving), m.OutD, m.OutEase)
	if leaving {
		e.IgnoreInput(true)
	}
	// Out from wherever it got to: the exit starts at the values shown.
	o := max(0, min(in, 1)) * (1 - out)
	sc := (m.S0 + (1-m.S0)*in) + (m.S1-(m.S0+(1-m.S0)*in))*out
	y := m.Y0*(1-in) + (m.Y1-m.Y0*(1-in))*out
	// CSS's translateY() scale(): scaled first, so the move is not.
	if sc != 1 {
		e.Scale(sc, sc)
	}
	if y != 0 {
		e.Translate(0, y)
	}
	if o < 1 {
		e.Opacity(o)
	}
}
