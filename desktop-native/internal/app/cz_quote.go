package app

// The file quote popup's remaining FilePreview behaviour (tk_quote.go):
//
//   - its place: QuotePopup measures its height in a layout effect that runs
//     before its maxWidth applies, so a popup that wraps still sits one row
//     above the pointer and wraps downward onto the selection;
//   - the release point: the mouseup's clientX/Y, not the selection's end;
//   - 「翻译」: on a rendered Markdown document and on a plain-text file
//     (language 'plaintext'), the passage reads translated where it stands
//     until clicked (useInlineTranslate). The code view's rows are
//     virtualized, so a translated line scrolled out of view comes back
//     original.

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// czQuote is the popup's state beyond tkQuotePopup.
type czQuote struct {
	rowH         float32 // the first button's height: one row of actions
	sig          string  // the selection the parts are for
	parts        []ui.SelectedText
	lines        []int // the code line of each part, 0 for none
	kind, path   string
	translatable bool
	busy         bool

	// translated code lines, and the path they are for
	tx   []*czTx
	seen map[*czTx]bool
}

// czTx is a plain-text file's line read translated: runes start..end of
// its text, as drawn, read as text.
type czTx struct {
	path       string
	line       int
	para       string
	start, end int
	text       string
	hovered    bool
}

var (
	czQuotesMu sync.Mutex
	czQuotes   = map[*App]*czQuote{}
)

func (a *App) czQuote() *czQuote {
	czQuotesMu.Lock()
	defer czQuotesMu.Unlock()
	q := czQuotes[a]
	if q == nil {
		q = &czQuote{seen: map[*czTx]bool{}}
		czQuotes[a] = q
	}
	return q
}

// czQuotePointer is where the pointer let the selection go, when it did:
// inside the view and level with the selection (a selection made with the
// keyboard leaves the pointer elsewhere).
func czQuotePointer(sel ui.TextSelection, area ui.Rect) (float32, float32, bool) {
	x, y, r := sel.PointerX, sel.PointerY, sel.Rect
	if x < area.X || x > area.X+area.W || y < area.Y || y > area.Y+area.H {
		return 0, 0, false
	}
	if y < r.Y-artCodeRow || y > r.Y+r.H+artCodeRow {
		return 0, 0, false
	}
	return x, y, true
}

// czQuoteHeight is the height QuotePopup places itself by: one row of
// actions and its border, as measured before it wraps; h before a row
// was measured.
func (a *App) czQuoteHeight(h float32) float32 {
	if q := a.czQuote(); q.rowH > 0 {
		return q.rowH + 2
	}
	return h
}

// czQuoteRow records the first action's height.
func (a *App) czQuoteRow(b ui.Element) {
	if h := b.LayoutBounds().H; h > 0 {
		a.czQuote().rowH = h
	}
}

// czQuoteEvaluated keeps what a translation of the selection needs; the
// popup offers 「翻译」 for a rendered document and a plain-text file.
func (a *App) czQuoteEvaluated(sel ui.TextSelection, sig, kind, path, text string) {
	q := a.czQuote()
	q.sig, q.kind, q.path = sig, kind, path
	q.parts = append(q.parts[:0], sel.Parts...)
	q.lines = q.lines[:0]
	inTranslation := false
	for _, pt := range sel.Parts {
		n := a.tk.qLines[pt.ID]
		q.lines = append(q.lines, n)
		if kind == "md" {
			for _, t := range a.msgChrome().trans {
				if t.msgID == czFileTxID(path) && pt.Text == t.shown() {
					inTranslation = true
				}
			}
		}
		for _, t := range q.tx {
			if t.path == path && t.line == n && n > 0 {
				inTranslation = true
			}
		}
	}
	q.translatable = !inTranslation && (kind == "md" || kind == "code" && czPlaintext(path)) &&
		msgOffersTranslation(text, a.msgTranslateTarget())
}

// czFileTxID is the msgTranslation owner of a rendered document's passages.
func czFileTxID(path string) string { return "file:" + path }

// czPlaintext is getLanguageFromPath(path) == 'plaintext'.
func czPlaintext(path string) bool {
	ext := path
	if i := strings.LastIndexByte(ext, '.'); i >= 0 {
		ext = ext[i+1:]
	} else {
		ext = ""
	}
	switch strings.ToLower(ext) {
	case "ts", "tsx", "js", "jsx", "py", "rb", "go", "rs", "java", "kt", "swift", "c", "cpp", "h", "hpp", "cs",
		"php", "html", "css", "scss", "less", "json", "yaml", "yml", "md", "sql", "sh", "bash", "zsh", "xml",
		"toml", "ini", "vue", "svelte":
		return false
	}
	return true
}

// czQuoteBusy reports a translation on its way: the popup stays, spinning.
func (a *App) czQuoteBusy() bool { return a.czQuote().busy }

// czQuoteTranslateButton is QuotePopup's 「翻译」 button (after 「加入参考」),
// with its border on the left; it starts the translation when clicked.
func (a *App) czQuoteTranslateButton(c *ui.Context, p *theme.Palette, pop *tkQuotePopup) {
	q := a.czQuote()
	if !q.translatable || q.sig != pop.sig {
		return
	}
	label := i18n.T("translate.action", "Translate")
	if q.busy {
		label = i18n.T("translate.busy", "Translating…")
	}
	b := ui.ButtonBase(c.Key("translate")).Padding(3.25, 6.5).Gap(4.875).AlignItems(ui.Center).Label(label).
		Transition(colorFade(hoverDuration)).BorderWidth(0, 0, 0, 1).BorderColor(p.Border)
	if q.busy {
		b.Opacity(.6) // disabled:opacity-60
	} else if b.Hovered() {
		b.Background(p.Muted)
	}
	b.Children(func() {
		if q.busy {
			msgSpin(c, msgSelIcon, p.PopoverForeground)
		} else {
			ui.Icon(c, msgIcLanguages).Size(msgSelIcon, msgSelIcon).Shrink(0).TextColor(p.PopoverForeground)
		}
		ui.Text(c, label).FontSize(textXs).LineHeight(lhXs).FontWeight(500).TextColor(p.PopoverForeground).MaxLines(1)
	})
	if b.Clicked() && !q.busy {
		c.ClearTextSelection() // selection.removeAllRanges()
		a.czTranslate(pop)
	}
}

// czTranslateSegments is the server's translateSegments; e2e tests answer
// it themselves, as no model is set up there.
var czTranslateSegments = func(cl *api.Client, ctx context.Context, segs []string, target string) ([]string, error) {
	return cl.MsgTranslateSegments(ctx, segs, target)
}

// czTranslate is translateRange over the popup's selection: each selected
// paragraph (or line) part goes as a segment; the replies replace the parts
// where they stand, and the popup goes.
func (a *App) czTranslate(pop *tkQuotePopup) {
	q := a.czQuote()
	client, ctx := a.client, a.ctx
	if client == nil {
		return
	}
	var segs []string
	var keep []ui.SelectedText
	var lines []int
	for i, pt := range q.parts {
		if s := msgSelPartText(pt); strings.TrimSpace(s) != "" {
			segs, keep = append(segs, s), append(keep, pt)
			lines = append(lines, q.lines[i])
		}
	}
	if len(segs) == 0 {
		return
	}
	kind, path, sig := q.kind, q.path, q.sig
	q.busy = true
	target := msgTargetLanguageName(a.msgTranslateTarget())
	go func() {
		out, err := czTranslateSegments(client, ctx, segs, target)
		a.update(func() {
			q.busy = false
			if pop.sig == sig {
				pop.open, pop.dismissed = false, sig // .finally(() => setSelectionPopup(null))
			}
			if err == nil && len(out) != len(segs) {
				err = fmt.Errorf("%s", i18n.T("translate.failed", "Could not translate — try again."))
			}
			if err != nil {
				msg := msgErrText(err)
				if msg == "" {
					msg = i18n.T("translate.failed", "Could not translate — try again.")
				}
				a.showError(msg)
				return
			}
			for i, pt := range keep {
				if kind == "md" {
					a.msgAddTranslation(czFileTxID(path), pt.Text, pt.Start, pt.End, out[i])
					continue
				}
				if lines[i] == 0 {
					continue
				}
				n := len([]rune(pt.Text))
				t := &czTx{path: path, line: lines[i], para: pt.Text, start: min(max(pt.Start, 0), n), end: min(max(pt.End, 0), n), text: out[i]}
				kept := q.tx[:0]
				for _, o := range q.tx {
					if o.path != path || o.line != t.line {
						kept = append(kept, o)
					}
				}
				q.tx = append(kept, t)
				q.seen[t] = true // drawn by the next frame
			}
		})
	}()
}

// czTxSpans is line n of the code view of path as it reads: translated
// where a translation stands, its run underlined dotted at 35% (70% on
// hover), as the host translator marks it.
func (a *App) czTxSpans(path string, n int, spans []ui.Span) []ui.Span {
	q := a.czQuote()
	if len(q.tx) == 0 {
		return spans
	}
	for _, t := range q.tx {
		if t.path != path || t.line != n {
			continue
		}
		var para strings.Builder
		for _, s := range spans {
			para.WriteString(s.Text)
		}
		if para.String() != t.para {
			continue // the file changed under it
		}
		q.seen[t] = true
		base := ui.Span{}
		if len(spans) > 0 {
			base = spans[0]
		}
		r := []rune(t.para)
		mk := func(s string) ui.Span { x := base; x.Text = s; return x }
		tr := mk(t.text)
		dc := base.Color.Alpha(.35)
		if t.hovered {
			dc = base.Color.Alpha(.7)
		}
		tr.DottedUnderline, tr.DecorationColor, tr.DecorationThickness = true, dc, 1
		out := []ui.Span{}
		if t.start > 0 {
			out = append(out, mk(string(r[:t.start])))
		}
		out = append(out, tr)
		if t.end < len(r) {
			out = append(out, mk(string(r[t.end:])))
		}
		return out
	}
	return spans
}

// czTxLine makes a translated code line put the original back when clicked.
func (a *App) czTxLine(e ui.Element, n int) {
	q := a.czQuote()
	for _, t := range q.tx {
		if t.line != n || !q.seen[t] {
			continue
		}
		e.Cursor(ui.CursorPointer).Tooltip(i18n.T("translate.clickToRevert", "Click to show the original"))
		t.hovered = e.Hovered()
		if e.Clicked() {
			q.drop(t)
		}
		return
	}
}

func (q *czQuote) drop(t *czTx) {
	kept := q.tx[:0]
	for _, o := range q.tx {
		if o != t {
			kept = append(kept, o)
		}
	}
	q.tx = kept
	delete(q.seen, t)
}

// czTxPrune runs once a frame after the preview drew: a translated line
// the code view did not draw went out of view and reads original again.
func (a *App) czTxPrune() {
	q := a.czQuote()
	if len(q.tx) == 0 {
		return
	}
	kept := q.tx[:0]
	for _, t := range q.tx {
		if q.seen[t] {
			kept = append(kept, t)
		}
	}
	q.tx = kept
	clear(q.seen)
}

// czFileMdTranslations draws a rendered document's translated passages in
// place, as msgSelectionOptions does for messages.
func (a *App) czFileMdTranslations(p *theme.Palette, s *artState, o *markdown.Options) {
	a.x1TxReplace(p, o, func() string { return czFileTxID(s.files.view.path) }) // x1_translate.go
}

// czFileTx reports a translation of a document's passage, not a message's.
func czFileTx(t *msgTranslation) bool { return strings.HasPrefix(t.msgID, "file:") }
