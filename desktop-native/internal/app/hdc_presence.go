package app

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// AnimatePresence for herdr's lists and swaps: what has left stays built
// while it plays its exit, then goes.

type (
	hdcExitKey   struct{}
	hdcExitStKey struct{}
	hdcKeepKey   struct{}
)

// hdcKept is a list as last shown: the items still there and those leaving.
type hdcKept[T any] struct {
	shown []hdcShown[T]
}

// hdcShown is one item to build: Leaving while it plays its exit.
type hdcShown[T any] struct {
	Key     string
	V       T
	Leaving bool
	gone    time.Time
}

// hdcKeep merges cur into what was shown: an item no longer in cur stays
// where it stood, Leaving, for d; one coming back is no longer leaving.
func hdcKeep[T any](c *ui.Context, k *hdcKept[T], cur []T, key func(T) string, d time.Duration) []hdcShown[T] {
	now := c.Now()
	in := func(s string) int {
		for i := range cur {
			if key(cur[i]) == s {
				return i
			}
		}
		return -1
	}
	out := make([]hdcShown[T], 0, len(cur)+len(k.shown))
	done := make([]bool, len(cur))
	j := 0
	for _, pv := range k.shown {
		if i := in(pv.Key); i >= 0 {
			if done[i] {
				continue
			}
			// The items before it in cur first, then it.
			for ; j <= i; j++ {
				if !done[j] {
					done[j] = true
					out = append(out, hdcShown[T]{Key: key(cur[j]), V: cur[j]})
				}
			}
			if !done[i] {
				done[i] = true
				out = append(out, hdcShown[T]{Key: key(cur[i]), V: cur[i]})
			}
			continue
		}
		if !pv.Leaving {
			pv.Leaving, pv.gone = true, now
		}
		if left := d - now.Sub(pv.gone); left > 0 {
			out = append(out, pv)
			c.After(left)
		}
	}
	for ; j < len(cur); j++ {
		if !done[j] {
			out = append(out, hdcShown[T]{Key: key(cur[j]), V: cur[j]})
		}
	}
	k.shown = out
	return out
}

// hdcKeepOn keeps the list's state on host.
func hdcKeepOn[T any](c *ui.Context, host ui.Element, cur []T, key func(T) string, d time.Duration) []hdcShown[T] {
	return hdcKeep(c, ui.Local(host, hdcKeepKey{}, func() hdcKept[T] { return hdcKept[T]{} }), cur, key, d)
}

// hdcExit plays e's exit once it is leaving: v from 1 in place to 0 gone
// over d along ease, set as opacity and scale toward s1. It returns v.
func hdcExit(e ui.Element, leaving bool, s1 float32, d time.Duration, ease ui.Easing) float32 {
	v := e.AnimateWith(hdcExitKey{}, 1-boolf(leaving), d, ease)
	if v < 1 {
		sc := s1 + (1-s1)*v
		e.Opacity(v).Scale(sc, sc)
	}
	if leaving {
		e.IgnoreInput(true)
	}
	return v
}

// hdcRiseOut is RISE in a popLayout presence: the swapped-out content,
// laid over where it stood, fades and sinks 4px over LEAVE.
func hdcRiseOut(c *ui.Context, key any, fn func()) ui.Element {
	e := ui.Column(c.Key(key)).Absolute().Top(0).Left(0).Right(0).IgnoreInput(true)
	first := ui.Local(e, hdcExitStKey{}, func() bool { return true })
	if *first {
		*first = false
		e.Jump(hdcExitKey{}, 1)
	}
	v := e.AnimateWith(hdcExitKey{}, 0, hdcLeaveD, hdcEaseOut)
	e.Opacity(v).Translate(0, 4*(1-v))
	e.Children(fn)
	return e
}

// hdcFramerEaseOut is framer-motion's "easeOut".
var hdcFramerEaseOut = ui.CubicBezier(0, 0, .58, 1)

// hdcPillCount is the pill's presence list: the count while there is one.
func hdcPillCount(n int) []int {
	if n == 0 {
		return nil
	}
	return []int{n}
}

// hdcBarGhostSt is the bar that was handed over, while it fades out.
type hdcBarGhostSt struct {
	kind    string
	n       int // tells one handover's ghost from the next
	on      bool
	restart *hdcRestart
	prompt  hdcPromptSt
}

// hdcBarHandover notes, before the bars' state moves on, the bar that a
// new one replaces, with what it needs to be built once more.
func hdcBarHandover(ps *hdcPaneSt, bar string, restart *hdcRestart) {
	g := &ps.barGhost
	if ps.barShown == "restart" && restart != nil {
		g.restart = restart
	}
	if bar == "" || ps.barShown == "" || bar == ps.barShown {
		return
	}
	g.kind, g.on = ps.barShown, true
	g.n++
	if g.kind == "prompt" {
		g.prompt = ps.prompt
		g.prompt.ghost = true
		g.prompt.showScreen = false
	}
}

// hdcBarGhost builds the handed-over bar laid over the new one, fading
// and sinking out over LEAVE.
func (a *App) hdcBarGhost(c *ui.Context, ps *hdcPaneSt, body func(string, *hdcRestart)) {
	g := &ps.barGhost
	if !g.on || (g.kind == "restart" && g.restart == nil) {
		g.on = false
		return
	}
	e := hdcRiseOut(c, "ghost-"+itoa(g.n), func() {
		if g.kind == "prompt" {
			live := ps.prompt
			ps.prompt = g.prompt
			defer func() { g.prompt, ps.prompt = ps.prompt, live }()
		}
		body(g.kind, g.restart)
	})
	if e.Settled(hdcExitKey{}) {
		g.on = false
	}
}
