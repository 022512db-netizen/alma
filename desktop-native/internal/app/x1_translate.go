package app

// Inline translation as lib/inlineTranslation/core.ts does it: a
// translation is written where the selected text stood, inside the
// paragraph it was selected in, and the rest of that paragraph keeps its
// formatting (bold, code, links stay as they were). A translation belongs
// to the message (data-message-id) it was made in: the same paragraph text
// in another message reads untranslated.

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"

	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// x1TxState notes which message's markdown is being built and where each
// message row was last drawn, to tell which message a selection is in.
type x1TxState struct {
	owner string
	frame uint64
	rows  map[string]x1TxRowRect
}

type x1TxRowRect struct {
	r     ui.Rect
	frame uint64
}

var x1TxStates = map[*App]*x1TxState{}

func (a *App) x1Tx() *x1TxState {
	s := x1TxStates[a]
	if s == nil {
		s = &x1TxState{rows: map[string]x1TxRowRect{}}
		x1TxStates[a] = s
	}
	return s
}

// x1TxFrame starts a frame: rows noted before it are a frame old.
func (a *App) x1TxFrame() {
	s := a.x1Tx()
	s.frame++
	if len(s.rows) > 512 {
		for id, r := range s.rows {
			if r.frame+2 < s.frame {
				delete(s.rows, id)
			}
		}
	}
}

// x1TxOwn makes msgID the owner of the markdown built until the returned
// func runs (defer it): the data-message-id around the message's row.
func (a *App) x1TxOwn(msgID string) func() {
	s := a.x1Tx()
	prev := s.owner
	s.owner = msgID
	return func() { s.owner = prev }
}

// x1TxRow notes where message msgID's row is (its last frame's bounds).
func (a *App) x1TxRow(row ui.Element, msgID string) {
	s := a.x1Tx()
	s.rows[msgID] = x1TxRowRect{r: row.Bounds(), frame: s.frame}
}

// x1TxSelMessage is findSelectionSource's data-message-id: of the messages
// whose text holds the selection (want, msgSelNorm'd), the one whose row
// the selection overlaps most. "" when no row on screen holds it.
func (a *App) x1TxSelMessage(ts *threadState, sel ui.TextSelection, want string) string {
	s := a.x1Tx()
	best, area := "", float32(0)
	for i := range ts.data.Messages {
		m := &ts.data.Messages[i]
		rr, ok := s.rows[m.ID]
		if !ok || rr.frame+2 < s.frame {
			continue
		}
		ov := x1RectOverlap(rr.r, sel.Rect)
		if ov <= area {
			continue
		}
		if !strings.Contains(msgSelNorm(messageText(m)), want) {
			continue
		}
		best, area = m.ID, ov
	}
	return best
}

// x1TxSelRow is the message of ts whose row on screen the selection
// overlaps most, its text aside: what a row shows is not always in its
// text parts (a link, a tool's output, reasoning). "" when none does.
func (a *App) x1TxSelRow(ts *threadState, sel ui.TextSelection) string {
	s := a.x1Tx()
	best, area := "", float32(0)
	for i := range ts.data.Messages {
		m := &ts.data.Messages[i]
		rr, ok := s.rows[m.ID]
		if !ok || rr.frame+2 < s.frame {
			continue
		}
		if ov := x1RectOverlap(rr.r, sel.Rect); ov > area {
			best, area = m.ID, ov
		}
	}
	return best
}

// x1RectOverlap is the area a and b share; a zero-height selection
// rectangle counts its width.
func x1RectOverlap(a, b ui.Rect) float32 {
	w := min(a.X+a.W, b.X+b.W) - max(a.X, b.X)
	h := min(a.Y+a.H, b.Y+b.H) - max(a.Y, b.Y)
	if w < 0 || h < 0 {
		return 0
	}
	return max(w, 1) * max(h, 1)
}

// x1TxReplace makes o show the translations of owner()'s text in place,
// each in the paragraph (heading, cell) it was selected in.
func (a *App) x1TxReplace(p *theme.Palette, o *markdown.Options, owner func() string) {
	o.Replace = func(d *parser.Document, i int, text string) (markdown.Replacement, bool) {
		st := a.msgChrome()
		if len(st.trans) == 0 || text == "" {
			return markdown.Replacement{}, false
		}
		id := owner()
		if id == "" {
			return markdown.Replacement{}, false
		}
		for _, t := range st.trans {
			if t.msgID != id {
				continue
			}
			start, end, ok := x1TxRange(t, text)
			if !ok {
				continue
			}
			return markdown.Replacement{Start: start, End: end, Text: t.text, Build: func(c *ui.Context, s ui.Span) {
				a.x1TxRun(c, p, t, s)
			}}, true
		}
		return markdown.Replacement{}, false
	}
}

// x1TxRange is where translation t stands in a paragraph reading text:
// the selection's paragraph text is the paragraph's own, or it with a list
// marker in front.
func x1TxRange(t *msgTranslation, text string) (int, int, bool) {
	shift := 0
	if t.para != text {
		if !strings.HasSuffix(t.para, text) {
			return 0, 0, false
		}
		shift = utf8.RuneCountInString(t.para) - utf8.RuneCountInString(text)
		if shift > 8 || strings.TrimFunc(t.para[:len(t.para)-len(text)], func(r rune) bool {
			return unicode.IsSpace(r) || unicode.IsDigit(r) || strings.ContainsRune(".)•-*￼", r)
		}) != "" {
			return 0, 0, false // not a marker: another paragraph's tail
		}
	}
	start, end := max(t.start-shift, 0), t.end-shift
	if end <= start {
		return 0, 0, false
	}
	return start, end, true
}

// x1TxOwnerID is the owner of the message markdown being built.
func (a *App) x1TxOwnerID() string { return a.x1Tx().owner }

// x1TxRun is the translation span: underlined dashed at 35% (70% on
// hover) of its text's colour, a plain click putting the original back.
func (a *App) x1TxRun(c *ui.Context, p *theme.Palette, t *msgTranslation, s ui.Span) {
	fg := s.Color
	if fg == (ui.Color{}) {
		fg = p.Foreground
	}
	l := ui.Link(c, "", "")
	dc := fg.Alpha(.35)
	if l.Hovered() {
		dc = fg.Alpha(.7)
	}
	l.TextColor(fg).Tooltip(i18n.T("translate.clickToRevert", "Click to show the original")).Cursor(ui.CursorPointer)
	s.DottedUnderline, s.DecorationColor, s.DecorationThickness = true, dc, 1
	l.Children(func() { ui.RichText(c, s) })
	if l.Clicked() {
		if sel, ok := c.TextSelection(); ok && len(sel.Parts) > 0 && sel.Dragging {
			return // a drag-select over it does not revert
		}
		a.x1TxDrop(t)
		c.Invalidate()
	}
}

// x1TxDrop puts translation t's original back.
func (a *App) x1TxDrop(t *msgTranslation) {
	cs := a.msgChrome()
	out := cs.trans[:0]
	for _, o := range cs.trans {
		if o != t {
			out = append(out, o)
		}
	}
	cs.trans = out
}

// x1TxEdges keeps the original's edge whitespace around a translation, as
// core.ts apply does, so it does not glue itself to neighbouring words.
func x1TxEdges(seg, text string) string {
	text = strings.TrimSpace(text)
	if seg != "" {
		if r, _ := utf8.DecodeRuneInString(seg); unicode.IsSpace(r) {
			text = " " + text
		}
		if r, _ := utf8.DecodeLastRuneInString(seg); unicode.IsSpace(r) {
			text += " "
		}
	}
	return text
}
