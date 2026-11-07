package markdown

import (
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
)

// Appear is how Options.Appear sees a top-level block while text streams
// in: El, the block's element, Doc and Block, the block, At, when the
// block first showed (zero for one already shown when the view first
// showed, or before the text streamed), and After, how many top-level
// blocks follow it.
type Appear struct {
	El    ui.Element
	Doc   *parser.Document
	Block int
	At    time.Time
	After int
}

// appearState is when each top-level block first showed, by where it
// starts and its kind, as a web view's elements mount: a paragraph that
// turns into a table is a new block.
type appearState struct {
	seen  map[appearKey]time.Time
	first bool // this build is the view's first
	on    bool // the text streams or reveals
	words func(at int) float32
}

type appearKey struct {
	start int
	kind  parser.Kind
}

// begin readies the build: with Options.Appear, blocks no longer fade by
// themselves, and words fade only in paragraphs (paraFade).
func (ap *appearState) begin(st *viewState, on, changed bool) {
	ap.words = st.fade
	if st.o.Appear == nil {
		return
	}
	st.fade = nil
	ap.first = ap.seen == nil
	if ap.seen == nil || changed {
		ap.seen = map[appearKey]time.Time{}
	}
	ap.on = on
}

// block asks Options.Appear about top-level block j, built as el.
func (ap *appearState) block(c *ui.Context, st *viewState, el ui.Element, j int) {
	if st.o.Appear == nil {
		return
	}
	d := st.doc
	b := d.Block(j)
	k := appearKey{b.Start, b.Kind}
	at, ok := ap.seen[k]
	if !ok {
		if !ap.first && ap.on {
			at = c.Now()
		}
		ap.seen[k] = at
	}
	if !ap.on {
		return
	}
	after := 0
	for n := b.Next; n < d.Block(0).Next; n = d.Block(n).Next {
		if d.Block(n).Kind != parser.FootnoteDefinition {
			after++
		}
	}
	st.o.Appear(c, Appear{El: el, Doc: d, Block: j, At: at, After: after})
}

// paraFade is how the words of block b fade: as the view's reveal fades
// them, or, with Options.Appear, only in a paragraph outside a tight
// list's item, as a web view fades the words of its p elements.
func (st *viewState) paraFade(b *parser.Block) func(at int) float32 {
	if st.o.Appear == nil {
		return st.fade
	}
	if b.Kind != parser.Paragraph {
		return nil
	}
	d := st.doc
	if b.Parent > 0 {
		if it := d.Block(b.Parent); it.Kind == parser.Item && it.Parent > 0 && d.Block(it.Parent).Tight {
			return nil
		}
	}
	return st.ap.words
}
