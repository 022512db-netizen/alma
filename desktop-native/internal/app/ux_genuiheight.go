package app

import "github.com/egoist/mygo/ui"

// ux_genuiheight: a generated widget opens at the height its page had
// (after T3Code #38458). A thread's widgets are let go a while after it
// is left (bpgSweep); back on it, each was built again at no height and
// grew when its page measured itself, so the rows under it moved and the
// restored scroll position slid away on every return. The height each
// page last reported outlives its widget, and a widget being loaded again
// keeps that much room until its page is shown.

// bpgHold builds body in a column that keeps the widget key's last height
// while it loads again; a streaming widget grows as it is written.
func (a *App) bpgHold(c *ui.Context, key string, ready, streaming bool, body func()) {
	col := ui.Column(c.Key("bpg-hold"))
	if h := a.bpg().heights[key]; h > 0 && !ready && !streaming {
		col.MinHeight(h)
	}
	col.Children(body)
}
