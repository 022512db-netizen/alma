package app

import (
	"math"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

// c2TeamMarkdown is <Response isStreaming={streaming}>: Alma's reply
// still being written reveals as it comes (the chat's fade), the rest
// render finished.
func (a *App) c2TeamMarkdown(c *ui.Context, st *cvTeamState, r *cvTeamRow) {
	if st.generating && r.alma && r.streamingEligible {
		markdown.Stream(c.Key("md"), r.text, &st.md)
		return
	}
	markdown.View(c.Key("md"), r.text, &st.md)
}

// c2TeamJump is scrollIntoView({block: 'center', behavior: 'smooth'}) on
// the row a jump lands on: it centres once its box is known.
func (a *App) c2TeamJump(st *cvTeamState, r *cvTeamRow, row ui.Element) {
	a.c2().teamJump = r.slot
	if row.Bounds().H == 0 {
		row.ScrollIntoView() // not laid out yet: bring it near, centre next frame
	}
}

// c2TeamCenter scrolls the message list so the jumped-to row's middle
// sits at the list's middle, within its content.
func (a *App) c2TeamCenter(c *ui.Context, st *cvTeamState, r *cvTeamRow, row ui.Element) {
	s := a.c2()
	if s.teamJump == "" || s.teamJump != r.slot {
		return
	}
	b, sb := row.Bounds(), st.scroll.Bounds(c)
	if b.H == 0 || sb.H == 0 {
		return
	}
	s.teamJump = ""
	cur := min(st.scroll.Y, st.scroll.MaxY)
	y := cur + (b.Y - sb.Y) + b.H/2 - sb.H/2
	y = float32(math.Max(0, math.Min(float64(y), float64(st.scroll.MaxY))))
	st.pinned = false
	st.scroll.ScrollTo(0, y, e2SmoothScroll(y-cur)) // e2_team.go
}
