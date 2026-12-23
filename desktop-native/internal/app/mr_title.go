package app

import (
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/api"
)

// mrMetaPhase is where ThreadMetaSummary's settle is.
type mrMetaPhase int

const (
	mrMetaIdle    mrMetaPhase = iota
	mrMetaDipping             // isSettling: tweening to .68, old info shown
	mrMetaRising              // swapped: tweening back to 1
)

// mrMetaHeld is the summary ThreadMetaSummary keeps showing (displayInfo)
// until its 70ms swap timer fires.
type mrMetaHeld struct {
	n         int
	incognito bool
	ws        *api.CVWorkspace
}

// mrMetaState is the settle of one App's title metadata.
type mrMetaState struct {
	id     string // identityRef: the thread id
	init   bool
	phase  mrMetaPhase
	t0     time.Time // the running tween's start
	from   float32   // the opacity it started from
	swapAt time.Time // when displayInfo takes the new info
	held   mrMetaHeld
	// shownLast is what the last frame showed.
	shownLast mrMetaHeld
}

var mrMetaStates = map[*App]*mrMetaState{}

// mrMetaValue is the opacity at now: framer-motion's 160ms
// [.22,1,.36,1] tween from `from` to .68 while dipping, to 1 while rising.
func (s *mrMetaState) value(now time.Time) float32 {
	to := float32(1)
	switch s.phase {
	case mrMetaIdle:
		return 1
	case mrMetaDipping:
		to = 0.68
	}
	t := float32(now.Sub(s.t0)) / float32(cvSettleDur)
	t = max(0, min(1, t))
	return s.from + (to-s.from)*cvSettleEase(t)
}

// step advances the settle to now for identity id and the live summary,
// and returns what to show and the opacity.
func (s *mrMetaState) step(now time.Time, id string, live mrMetaHeld) (mrMetaHeld, float32) {
	if !s.init {
		s.init, s.id = true, id
	}
	if id != s.id {
		// A new identity: dip from wherever it is, keeping the info on
		// screen (the old, or the one still held) for 70ms more.
		v := s.value(now)
		if s.phase != mrMetaDipping {
			s.held = s.shownLast
		}
		s.id, s.phase, s.t0, s.from, s.swapAt = id, mrMetaDipping, now, v, now.Add(cvSettleDelay)
	}
	if s.phase == mrMetaDipping && !now.Before(s.swapAt) {
		v := s.value(s.swapAt)
		s.phase, s.t0, s.from = mrMetaRising, s.swapAt, v
	}
	if s.phase == mrMetaRising && now.Sub(s.t0) >= cvSettleDur {
		s.phase = mrMetaIdle
	}
	shown := live
	if s.phase == mrMetaDipping {
		shown = s.held
	}
	s.shownLast = shown
	return shown, s.value(now)
}

// mrMetaDip is ThreadMetaSummary's identity settle on row: when the thread
// changes, the old summary stays 70ms while the row tweens to opacity .68
// with blur(.8px), then the new one shows and it tweens back, 160ms
// [.22,1,.36,1] each (framer interpolates the blur with the opacity). It
// returns the summary to draw.
func (a *App) mrMetaDip(c *ui.Context, row ui.Element, n int, incognito bool, ws *api.CVWorkspace) (int, bool, *api.CVWorkspace) {
	s := mrMetaStates[a]
	if s == nil {
		s = &mrMetaState{}
		mrMetaStates[a] = s
	}
	shown, v := s.step(c.Now(), a.current, mrMetaHeld{n, incognito, ws})
	if s.phase != mrMetaIdle {
		c.AnimationFrame()
	}
	if v < 1 {
		row.Opacity(v).Blur(mrMetaBlur(v))
	}
	return shown.n, shown.incognito, shown.ws
}

// mrMetaSettling is whether the meta still shows, or fades from, the last
// conversation's summary.
func (a *App) mrMetaSettling() bool {
	s := mrMetaStates[a]
	return s != nil && s.phase != mrMetaIdle
}

// mrMetaBlur is the blur that goes with opacity v: 0 at 1, .8px at .68.
func mrMetaBlur(v float32) float32 {
	return max(0, 2.5*(1-v))
}
