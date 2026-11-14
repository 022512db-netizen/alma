package app

import (
	"strconv"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// Resizing a spreadsheet preview's columns (T3Code #35548): the header
// row's column edges drag, a guide down the table while they do, and a
// double click gives the column back its automatic width. The widths stay
// with the open preview; the file is never written.

const (
	ux24ColMin = 24
	ux24ColMax = 1200
)

// ux24ColW is a sheet's hand-set column widths.
type ux24ColW struct {
	w    map[int]float32
	gen  int // bumped on each change, so the layout runs again
	drag int // the column being dragged plus one, 0 none
	from float32
	move float32
}

func (u *ux24ColW) set(k int, w float32) {
	if u.w == nil {
		u.w = map[int]float32{}
	}
	u.w[k] = min(max(w, ux24ColMin), ux24ColMax)
	u.gen++
}

func (u *ux24ColW) reset(k int) {
	if _, ok := u.w[k]; ok {
		delete(u.w, k)
		u.gen++
	}
}

// apply puts the hand-set widths over the automatic ones.
func (u *ux24ColW) apply(w []float32) {
	for k, v := range u.w {
		if k < len(w) {
			w[k] = v
		}
	}
}

// ux24ColHandles draws the drag handles on the header row's column edges.
func (a *App) ux24ColHandles(c *ui.Context, p *theme.Palette, sh *apSheet, xs []float32, firstCol, lastCol int, headH, tableH float32) {
	u := &sh.colW
	label := i18n.T("artifactsUi.resizeColumn", "Drag to resize, double-click to fit")
	for k := firstCol; k < lastCol; k++ {
		x := xs[k+1]
		h := ui.Box(c.Key("ux24-col-" + strconv.Itoa(k))).Absolute().Left(x - 3).Top(0).Width(7).Height(headH).Cursor(ui.CursorResizeEW)
		dragging := u.drag == k+1
		if !dragging {
			h.Tooltip(label)
		}
		if dx, _, ok := h.Dragged(); ok {
			if !dragging {
				u.drag, u.from, u.move = k+1, xs[k+1]-xs[k], 0
				dragging = true
			}
			u.move += dx
			u.set(k, u.from+u.move)
		} else if dragging {
			u.drag = 0
			dragging = false
		}
		if h.DoubleClicked() {
			u.reset(k)
		}
		if dragging || h.Hovered() {
			// The guide: the edge, down the whole table while dragging.
			gh := headH
			if dragging {
				gh = tableH
			}
			ui.Box(c.Key("ux24-guide-" + strconv.Itoa(k))).Absolute().Left(x - 1).Top(0).Width(2).Height(gh).Background(p.Primary.Alpha(.6)).PassThrough()
		}
	}
}
