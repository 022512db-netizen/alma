package app

import (
	"math"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

// mzTaskScroll is a task card body's scroll (TaskToolView's scrollRef):
// while the subagent streams it stays at the bottom, unless the user has
// scrolled up out of the last 48px of it.
type mzTaskScroll struct {
	st     ui.ScrollState
	y      float32
	pinned bool
}

// mzTaskScrollOf tracks the scroll of the task card body sc under key
// and keeps it at its end while streaming.
func (a *App) mzTaskScrollOf(sc ui.Element, key string, streaming bool) ui.Element {
	s := a.mzS()
	if s.tasks == nil {
		s.tasks = map[string]*mzTaskScroll{}
	}
	e := s.tasks[key]
	if e == nil {
		e = &mzTaskScroll{pinned: true}
		s.tasks[key] = e
	}
	st := &e.st
	// Pinned while within 48px of the end, or while the user has not moved
	// it up since the last frame (content growing past 48px in one frame).
	e.pinned = st.MaxY-st.Y < 48 || e.pinned && st.Y >= e.y-.5
	if streaming && e.pinned {
		st.Y = math.MaxFloat32
	}
	e.y = min(st.Y, st.MaxY)
	return sc.TrackScroll(st)
}

// mzResultMD is RESULT_MARKDOWN_CLASS: the task's result in the prose
// look at text-sm (11.375px over 18.2px).
func (a *App) mzResultMD(md *msgUIState) *markdown.Options {
	s := a.mzS()
	if s.result == nil || s.resultOf != md.prose.Theme {
		o := &markdown.Options{}
		src := &md.prose
		msgCopyOptions(o, src)
		o.Block, o.LinkObject, o.LinkElement = src.Block, src.LinkObject, src.LinkElement
		o.LinkIcon, o.LinkLabel, o.CodeLink = src.LinkIcon, src.LinkLabel, src.CodeLink
		th := *src.Theme
		th.FontSize = textSm
		o.Theme = &th
		s.result, s.resultOf = o, src.Theme
	}
	return s.result
}
