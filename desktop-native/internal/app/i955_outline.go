package app

// i955: the markdown preview's outline (yetone/alma-releases#955). A long
// document's top-level headings list beside it: a click brings that
// heading to the top, and the section being read is the one marked. It
// shows by itself for a long document in a wide enough preview; the
// header's button shows or hides it, and that choice is kept.

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"

	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

var artFIListTree = lucide(`<path d="M21 12h-8"></path><path d="M21 6H8"></path><path d="M21 18h-8"></path><path d="M3 6v4c0 1.1.9 2 2 2h3"></path><path d="M3 10v6c0 1.1.9 2 2 2h3"></path>`)

const (
	mdoMinHeads  = 3   // fewer headings: no outline
	mdoAutoLines = 60  // shown by itself from this many lines
	mdoAutoWidth = 620 // in a preview at least this wide
	mdoWidth     = 200
	mdoMinWidth  = 440 // a narrower preview has no room for it
	mdoPrefKey   = "alma.filePreview.outline"
	mdoTopPad    = 8 // room left above a heading brought to the top
)

// mdoState is the outline of the document the preview shows.
type mdoState struct {
	doc   *parser.Document
	src   string
	heads []markdown.OutlineHeading
	lines int
	// y is where each heading's block starts in the scrolled content, as
	// last built (a long document builds only what is near the view).
	y map[int]float32
	// top is the last block built at or above the top of the view this
	// frame; topSeen says one was.
	top     int
	topSeen bool
	// cur is the heading of the section being read; pick a heading clicked
	// but not built yet, to bring to the top once it is; held keeps cur
	// on the one clicked until the reader scrolls from heldY.
	cur, pick int
	held      bool
	heldY     float32
	scrolled  int // cur when the list last scrolled it into view
	// choice: 0 by the document's length, 1 shown, -1 hidden.
	choice int8
	loaded bool
	w      float32 // the preview's width, as last laid out
}

// see takes the view's document: a new or changed one starts over.
func (o *mdoState) see(d *parser.Document) {
	if d == o.doc && d.Source() == o.src {
		return
	}
	o.doc, o.src = d, d.Source()
	o.heads = markdown.Outline(d)
	o.lines = strings.Count(o.src, "\n") + 1
	clear(o.y)
	o.cur, o.pick, o.held, o.scrolled = 0, 0, false, -1
}

// shown says whether the outline shows beside the document.
func (o *mdoState) shown() bool {
	if !o.loaded {
		o.loaded = true
		var on bool
		if artPrefGet(mdoPrefKey, &on) {
			o.choice = -1
			if on {
				o.choice = 1
			}
		}
	}
	if len(o.heads) < mdoMinHeads || o.w > 0 && o.w < mdoMinWidth {
		return false
	}
	switch o.choice {
	case 1:
		return true
	case -1:
		return false
	}
	return o.lines >= mdoAutoLines && o.w >= mdoAutoWidth
}

// current is the heading of the section at the top of the view: the
// last one before the block there, in the document's order, whether or
// not it is built (a long document builds only what is near the view).
func (o *mdoState) current() int {
	if len(o.heads) == 0 {
		return 0
	}
	cur := o.heads[0].Block
	if !o.topSeen {
		return cur
	}
	for _, h := range o.heads {
		if h.Block > o.top {
			break
		}
		cur = h.Block
	}
	return cur
}

// mdoAround notes where each top-level block is built (Options.Around):
// the headings' places, and the block at the top of the view.
func (a *App) mdoAround(st *artFilesState) func(c *ui.Context, d *parser.Document, i int, build func()) {
	return func(c *ui.Context, d *parser.Document, i int, build func()) {
		o := &st.mdo
		o.see(d)
		box := ui.Column(c.Key("mdo-" + strconv.Itoa(i))).FillWidth()
		box.Children(build)
		r := box.Bounds()
		if r.H <= 0 || st.mdVis.H <= 0 {
			return
		}
		y := r.Y - st.mdVis.Y + st.mdScroll.Y
		if d.Block(i).Kind == parser.Heading {
			if o.y == nil {
				o.y = map[int]float32{}
			}
			o.y[i] = y
		}
		if y <= st.mdScroll.Y+mdoTopPad+16 && (!o.topSeen || i > o.top) {
			o.top, o.topSeen = i, true
		}
	}
}

// mdoButton is the header's Outline toggle.
func (a *App) mdoButton(c *ui.Context, p *theme.Palette, st *artFilesState, btn artFIBtn) {
	o := &st.mdo
	if len(o.heads) < mdoMinHeads || o.w > 0 && o.w < mdoMinWidth {
		return
	}
	on := o.shown()
	btn.active = on
	if btn.build(c.Key("pv-outline"), p, artFIListTree, i18n.T("artifactsUi.outline", "Outline")).Clicked() {
		o.choice = 1
		if on {
			o.choice = -1
		}
		artPrefSet(mdoPrefKey, !on)
	}
}

// mdoTrack follows the reading after the view is built: a clicked
// heading comes to the top once it is built, and the mark follows the
// scroll.
func (a *App) mdoTrack(st *artFilesState) {
	o := &st.mdo
	if o.pick != 0 {
		if y, ok := o.y[o.pick]; ok {
			st.mdScroll.Y = max(0, y-mdoTopPad)
			o.heldY = min(st.mdScroll.Y, st.mdScroll.MaxY)
			o.pick = 0
			st.md.Anchor = "" // a document opened next must not go there
		}
		return
	}
	if o.held && mdoAbs(st.mdScroll.Y-o.heldY) > 2 {
		o.held = false
	}
	if !o.held {
		o.cur = o.current()
	}
}

// mdoGo brings heading h to the top of the view.
func (a *App) mdoGo(st *artFilesState, h markdown.OutlineHeading) {
	o := &st.mdo
	o.cur, o.held = h.Block, true
	if y, ok := o.y[h.Block]; ok {
		st.mdScroll.Y = max(0, y-mdoTopPad)
		o.heldY = min(st.mdScroll.Y, st.mdScroll.MaxY)
		return
	}
	// Not built yet: the view builds it and scrolls to it, and mdoTrack
	// then brings it to the top.
	o.pick = h.Block
	st.md.Anchor = h.Slug
	st.md.AnchorVersion++
}

// mdoPanel is the outline column beside the document.
func (a *App) mdoPanel(c *ui.Context, p *theme.Palette, st *artFilesState) {
	o := &st.mdo
	top := 6
	for _, h := range o.heads {
		top = min(top, h.Level)
	}
	ui.Column(c.Key("mdo-panel")).Width(mdoWidth).Shrink(0).FillHeight().MinHeight(0).
		BorderWidth(0, 0, 0, 1).BorderColor(p.Border).Children(func() {
		ui.Scroll(c.Key("mdo-scroll")).Grow(1).FillWidth().MinHeight(0).Children(func() {
			ui.Column(c).FillWidth().Padding(9.75, 6.5).Gap(1).Children(func() {
				for _, h := range o.heads {
					cur := h.Block == o.cur
					b := ui.ButtonBase(c.Key("mdo-h"+strconv.Itoa(h.Block))).FillWidth().Justify(ui.Start).Radius(radiusXs).
						Padding(3.25, 6.5, 3.25, 6.5+float32(h.Level-top)*10).Label(h.Text).Tooltip(h.Text)
					fg := p.MutedForeground
					if cur {
						fg = p.Foreground
					}
					if b.Hovered() {
						b.Background(rowHover(p))
						fg = p.Foreground
					}
					b.Children(func() {
						t := ui.Text(c, h.Text).FontSize(textXs).LineHeight(lhXs).TextColor(fg).
							SingleLine().MinWidth(0).Ellipsis("…")
						if cur {
							t.FontWeight(500)
						}
					})
					if cur && o.scrolled != h.Block {
						b.ScrollIntoView()
						o.scrolled = h.Block
					}
					if b.Clicked() {
						a.mdoGo(st, h)
					}
				}
			})
		})
	})
}

func mdoAbs(f float32) float32 {
	if f < 0 {
		return -f
	}
	return f
}
