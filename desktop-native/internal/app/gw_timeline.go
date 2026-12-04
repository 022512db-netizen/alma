package app

// The Gallery's timeline: a rail down the grid's right edge with the years
// and months the pictures span, placed where each starts in the scroll. A
// hover names the month under the pointer; a press or a drag scrolls the
// grid there, so a long Gallery is a jump away from any month.

import (
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

const (
	gwTlW     = 44 // the rail's width, beside the grid
	gwTlMin   = 60 // how many pictures make the Gallery long enough for it
	gwTlLabel = 15 // the room a label takes on the rail
)

type gwTl struct {
	marks []gwTlMark
	// The pointer's place on the rail while it hovers or drags, and the
	// month there; kept while the bubble fades out.
	y     float32
	text  string
	pres  presence
	moved bool // the rail scrolled the grid this frame
}

// gwTlMark is where a month starts: its first (newest) picture's place in
// the grid.
type gwTlMark struct {
	ym int // year*12 + month-1
	y  float32
}

// gwImageTime is when the picture was made, in local time.
func gwImageTime(img *api.GwImage) (time.Time, bool) {
	if img.CreatedAt == "" {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339Nano, img.CreatedAt)
	if err != nil {
		ms, err2 := strconv.ParseInt(img.CreatedAt, 10, 64)
		if err2 != nil {
			return time.Time{}, false
		}
		t = time.UnixMilli(ms)
	}
	return t.Local(), true
}

func gwYM(t time.Time) int { return t.Year()*12 + int(t.Month()) - 1 }

func gwYMTime(ym int) time.Time {
	return time.Date(ym/12, time.Month(ym%12+1), 1, 0, 0, 0, 0, time.Local)
}

// gwTlMarks lists where each month starts in the laid-out grid, newest
// first; a picture with no date belongs to the month before it.
func gwTlMarks(images []api.GwImage, layout []gwCell) []gwTlMark {
	var marks []gwTlMark
	last := -1
	for i := range images {
		if i >= len(layout) {
			break
		}
		t, ok := gwImageTime(&images[i])
		if !ok {
			continue
		}
		ym := gwYM(t)
		if ym == last {
			continue
		}
		last = ym
		marks = append(marks, gwTlMark{ym: ym, y: layout[i].y})
	}
	return marks
}

// gwTlAt is the month showing at the top when the grid is scrolled to y:
// that of the first picture reaching below it.
func gwTlAt(images []api.GwImage, layout []gwCell, y float32) (int, bool) {
	for i := range layout {
		if i >= len(images) || layout[i].y+layout[i].h < y {
			continue
		}
		for j := i; j < len(images); j++ {
			if t, ok := gwImageTime(&images[j]); ok {
				return gwYM(t), true
			}
		}
		break
	}
	return 0, false
}

// gwTlText is a label on the rail: the year where one begins (and at the
// top, unless every picture is from this year), else the month.
type gwTlText struct {
	y    float32
	text string
	year bool
}

// gwTlLabels places the marks' labels on a rail h tall from top, years
// first, then the months that fit between them; the rest show as dots.
func gwTlLabels(marks []gwTlMark, maxY, top, h float32, thisYear int) (labels []gwTlText, dots []float32) {
	if maxY <= 0 || len(marks) == 0 {
		return nil, nil
	}
	pos := func(m gwTlMark) float32 { return top + h*min(1, max(0, m.y/maxY)) }
	years := false
	for _, m := range marks {
		if m.ym/12 != thisYear {
			years = true
			break
		}
	}
	isYear := func(i int) bool {
		if i == 0 {
			return years
		}
		return marks[i].ym/12 != marks[i-1].ym/12
	}
	fits := func(y float32) bool {
		for _, l := range labels {
			if d := l.y - y; d < gwTlLabel && d > -gwTlLabel {
				return false
			}
		}
		return true
	}
	placed := make([]bool, len(marks))
	for i, m := range marks {
		if y := pos(m); isYear(i) && fits(y) {
			labels = append(labels, gwTlText{y: y, text: strconv.Itoa(m.ym / 12), year: true})
			placed[i] = true
		}
	}
	for i, m := range marks {
		if placed[i] {
			continue
		}
		if y := pos(m); fits(y) {
			labels = append(labels, gwTlText{y: y, text: fxPaMonthShort(time.Month(m.ym%12 + 1))})
			placed[i] = true
		}
	}
	for i, m := range marks {
		if !placed[i] {
			dots = append(dots, pos(m))
		}
	}
	return labels, dots
}

// gwTimeline is the rail at the grid's right edge, and the bubble naming
// the month under the pointer.
func (a *App) gwTimeline(c *ui.Context, p *theme.Palette) {
	g := &a.gw().gal
	tl := &g.tl
	tl.moved = false
	top, bottom := 13+wxGalTopGap(), float32(13)
	rail := ui.Box(c.Key("gw-tl")).Absolute().Top(0).Bottom(0).Right(0).Width(gwTlW).Cursor(ui.CursorPointer)
	rb := rail.LayoutBounds()
	h := rb.H - top - bottom
	maxY := g.sc.MaxY
	ready := !g.hasMore && len(tl.marks) > 0 && maxY > 0 && h > 60
	_, py, over := rail.PointerPosition()
	_, _, held := rail.Dragged()
	hot := ready && (over || held)
	if hot {
		f := min(1, max(0, (py-top)/h))
		tl.y = top + f*h
		if ym, ok := gwTlAt(g.images, g.layout, f*maxY); ok {
			tl.text = hdsMonthTitle(gwYMTime(ym), false)
		}
		if held && g.sc.Y != f*maxY {
			g.sc.Y = f * maxY
			tl.moved = true
		}
	}
	if !ready {
		tl.pres.shown(false)
		return
	}
	labels, dots := gwTlLabels(tl.marks, maxY, top, h, time.Now().Year())
	muted := p.MutedForeground
	rail.Children(func() {
		for i, l := range labels {
			fg := muted
			if l.year {
				fg = p.Foreground.Alpha(.7)
			}
			ui.Text(c.Key("l"+strconv.Itoa(i)), l.text).FontSize(10.5).LineHeight(13 / 10.5).FontFeatures("tnum").TextColor(fg).NoWrap().
				Absolute().Right(8).Top(l.y - 6.5).PassThrough()
		}
		for i, y := range dots {
			ui.Box(c.Key("d"+strconv.Itoa(i))).Absolute().Right(14).Top(y-1.5).Size(3, 3).Radius(1.5).Background(muted.Alpha(.35)).PassThrough()
		}
		// Where the grid is now.
		at := top + h*min(1, max(0, g.sc.Y/maxY))
		ui.Box(c.Key("at")).Absolute().Right(2).Top(at-1).Size(3, 2).Radius(1).Background(p.Foreground.Alpha(.6)).PassThrough()
		if hot {
			ui.Box(c.Key("hair")).Absolute().Right(0).Top(tl.y-.5).Size(gwTlW, 1).Background(p.Foreground.Alpha(.35)).PassThrough()
		}
	})
	if !tl.pres.shown(hot && tl.text != "") {
		return
	}
	bg, ring, shadow := p.Popover.Alpha(.92), p.Border.Alpha(.7), ui.RGBA(0, 0, 0, .12)
	if p.Dark {
		bg, ring, shadow = p.Muted.Alpha(.92), p.Input.Alpha(.7), ui.RGBA(0, 0, 0, .45)
	}
	bub := ui.Row(c.Key("gw-tl-bubble")).Absolute().Right(gwTlW+4).Top(tl.y-13).Height(26).Radius(13).Padding(0, 10).
		AlignItems(ui.Center).PassThrough().BackdropBlur(24).Background(bg).Border(1, ring).Shadow(0, 3, 10, 0, shadow)
	d := hdcLeaveD
	if hot {
		d = 150 * time.Millisecond
	}
	v := tl.pres.progress(bub, hot, d, hdcEaseOut)
	s := .95 + .05*v
	bub.TransformOrigin(1, .5).Opacity(v).Scale(s, s)
	bub.Children(func() {
		ui.Text(c, tl.text).FontSize(12).FontWeight(500).FontFeatures("tnum").TextColor(p.Foreground).NoWrap()
	})
}
