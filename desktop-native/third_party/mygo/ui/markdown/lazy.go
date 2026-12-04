package markdown

// Windowing for long documents (alma patch): with Options.Visible, a view
// of many top-level blocks builds only those near the part of the window
// it shows in; the runs of blocks above and below take their room as one
// box each, of the heights the blocks had when last built, or a guess for
// those never built. A file's preview of thousands of blocks otherwise
// builds, lays out and commits every one of them on every frame.

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

// lazyMin is how many top-level blocks a document has before it is
// windowed: a shorter one builds whole, as without Options.Visible.
const lazyMin = 150

type lazyState struct {
	on   bool
	src  string
	n    int // the document's top-level blocks
	vis  ui.Rect
	top  float32 // the view's top in the window, as last drawn
	y    float32 // where the next block starts, in the window
	room float32 // the room of the blocks skipped since the last built
	at   int     // the first block of that run
	h    map[int]float32
	// was are the blocks built last frame, whose boxes' heights are
	// theirs; now those of this frame.
	was, now map[int]bool
	moved    bool
}

type lazyKey struct{ block int }
type lazyRoom struct{ block int }

// begin readies the frame of a view of src, whose element was last at r.
func (lz *lazyState) begin(c *ui.Context, st *viewState, src string, r ui.Rect) {
	lz.on = false
	if st.o.Visible == nil {
		return
	}
	if src != lz.src {
		lz.src = src
		lz.n = 0
		d := st.doc
		for j := 1; j < d.Block(0).Next; j = d.Block(j).Next {
			lz.n++
		}
		clear(lz.h)
		clear(lz.was)
	}
	if lz.n < lazyMin {
		return
	}
	lz.on = true
	if lz.h == nil {
		lz.h, lz.was, lz.now = map[int]float32{}, map[int]bool{}, map[int]bool{}
	}
	vis := st.o.Visible()
	top := r.Y
	if r.H <= 0 {
		// Not drawn yet: it starts where the part shown does, which is a
		// screen high until it has been laid out.
		top = vis.Y
		if vis.H <= 0 {
			vis.H = 1200
		}
	}
	lz.moved = top != lz.top || vis != lz.vis
	lz.top, lz.vis = top, vis
	lz.y, lz.room, lz.at = top, 0, -1
	lz.was, lz.now = lz.now, lz.was
	clear(lz.now)
	if lz.moved {
		// The window built from the last frame's place: one more frame
		// builds it from where the view now is.
		c.AnimationFrame()
	}
}

// skips reports whether block j, to end (a fold's last), whose margin is
// top, lies away from the part shown and is left as room.
func (lz *lazyState) skips(st *viewState, j, end int, top float32) bool {
	h, ok := lz.h[j]
	if !ok {
		h = lz.guess(st, j, end)
	}
	y := lz.y + top
	lz.y = y + h
	// A screen above and below what shows is built, so that a wheel's
	// turn finds its blocks there.
	margin := max(lz.vis.H, 400)
	if y+h >= lz.vis.Y-margin && y <= lz.vis.Y+lz.vis.H+margin {
		return false
	}
	if lz.at < 0 {
		lz.at = j
	}
	lz.room += top + h
	return true
}

// box makes the keyed column block j is built in, whose height last frame
// becomes the block's, after first giving the room of the blocks skipped
// before it.
func (lz *lazyState) box(c *ui.Context, j int) ui.Element {
	lz.flush(c, j)
	b := ui.Column(c.Key(lazyKey{j})).AlignSelf(ui.Stretch)
	if lz.was[j] {
		if h := b.LayoutBounds().H; h > 0 {
			lz.h[j] = h
		}
	} else if _, ok := lz.h[j]; !ok {
		// Built for the first time: the next frame places the rest by its
		// height rather than by a guess.
		c.AnimationFrame()
	}
	lz.now[j] = true
	return b
}

// flush gives the room of the blocks skipped, before block j (-1 at the
// end).
func (lz *lazyState) flush(c *ui.Context, j int) {
	if lz.at < 0 {
		return
	}
	ui.Box(c.Key(lazyRoom{j})).AlignSelf(ui.Stretch).Height(lz.room)
	lz.room, lz.at = 0, -1
}

// guess is the height of blocks j to end never built: their lines of
// text, as they wrap at a hundred characters.
func (lz *lazyState) guess(st *viewState, j, end int) float32 {
	d := st.doc
	src := d.Source()
	a, b := d.Block(j).Start, d.Block(end).End
	if a < 0 || b > len(src) || a > b {
		return 0
	}
	th := &st.th
	line := th.FontSize * th.LineHeight
	rows := 0
	for l := range strings.SplitSeq(src[a:b], "\n") {
		rows += 1 + len(l)/100
	}
	return float32(rows) * line
}
