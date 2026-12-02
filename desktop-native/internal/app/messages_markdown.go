package app

// The assistant's prose: 1.3em headings at 600 with 1.5em/0.5em around
// them, inline code as a quiet pill, and tables with their copy/download
// toolbar floating over the corner on hover.

import (
	"encoding/csv"
	"os"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"

	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

var msgIcDownload = lucide(`<path d="M12 15V3"></path><path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"></path><path d="m7 10 5 5 5-5"></path>`)

// Spacing on one scale, in ems of the 13px body: blocks 0.8em apart; a
// heading 1.5em below what comes before it and 0.5em above its text; a
// code block, table or card 1em clear above and below.
const (
	msgProseBlockGap   = .8
	msgProseHeadTop    = 1.5
	msgProseHeadBottom = .5
	msgProseFigureGap  = 1
)

// msgProseTheme turns th (a copy of a.md's) into the chat prose look.
func msgProseTheme(th *markdown.Theme, p *theme.Palette) {
	sizes := [6]float32{1.5, 1.3, 1.15, 1, 1, 1}
	for i := range th.Headings {
		th.Headings[i] = markdown.HeadingStyle{Size: sizes[i], Weight: 600, Color: p.Foreground, Top: msgProseHeadTop, Bottom: msgProseHeadBottom, LineHeight: 1.3}
	}
	th.BlockSpacing = msgProseBlockGap
	th.FigureSpacing = msgProseFigureGap
	// Inline code is a quiet pill: 11.5px mono (0.88em) at 90% over a 7%
	// wash of the text colour (not bg-muted, which a herdr chat's grey page
	// swallows), 4.5px across, 4px corners, so `paths` and `flags` in
	// prose read as code without shouting.
	fb1CodePill(th, p.Foreground.Alpha(.07), p.Foreground.Alpha(.9), 11.5, 4.5, 1.25, 4)
	// The table: its header a shade off the page, a hairline frame and row
	// lines, no fill under the body, cells 12px across and 6px down at
	// 12.5px, filling the column as Streamdown's w-full table.
	th.TableFill, th.TableNoColumnLines = true, true
	th.TableBorder = p.Border
	th.TableHeader = p.Muted.Alpha(.6)
	th.TableBody = ui.Color{}
	th.TableCellPadding = [2]float32{12 / textBody, 6 / textBody}
	th.TableFontSize = textSm / textBody
	th.TableLineHeight = lhSm
	th.TableMaxColumn = 1e4
	// Streamdown's blockquote: border-l-4 border-muted-foreground/30,
	// text-muted-foreground italic. Links: font-medium text-primary.
	th.QuoteBar, th.QuoteBarWidth, th.QuoteText = p.MutedForeground.Alpha(.3), 4, p.MutedForeground
	th.QuoteItalic = true
	th.QuotePadding = 13 / textBody // pl-4 (1rem)
	th.Link, th.LinkWeight = p.Primary, 500
}

// msgTableOverlay is the table's copy and download: a small toolbar
// floating at its top-right corner, shown while the table is hovered or
// the toolbar has focus, taking no room of its own.
func (a *App) msgTableOverlay(p *theme.Palette) func(c *ui.Context, d *parser.Document, i int, box ui.Element) {
	return func(c *ui.Context, d *parser.Document, i int, box ui.Element) {
		b := d.Block(i)
		if b.Kind != parser.Table || b.Open {
			return
		}
		src := d.Source()
		key := "table:" + itoa(b.Start) + ":" + itoa(len(src))
		btn := ghostIcon{w: 22, radius: radiusSm, icon: 13, fg: p.MutedForeground, hoverFg: p.Foreground}
		bar := ui.Row(c.Key(key)).Absolute().Top(5).Right(5).Gap(1).Padding(1).
			Background(p.Background).Border(1, p.Border).Radius(radiusMd)
		copied := false
		if t := a.copiedAt[key]; !t.IsZero() && c.Now().Sub(t) < 2*time.Second {
			copied = true
		}
		op := float32(0)
		if box.Hovered() || bar.FocusWithin() || copied {
			op = 1
		}
		// Fades in and out as the pointer comes and goes (ease, 150ms).
		op = bar.AnimateWith("op", op, 150*time.Millisecond, ui.CubicBezier(.25, .1, .25, 1))
		bar.Opacity(op)
		bar.Children(func() {
			icon := luCopy
			if copied {
				icon = luCheck
			}
			if btn.build(c.Key("copy"), p, icon, i18n.T("streamdown.copyTable", "Copy table")).Clicked() {
				c.WriteClipboard(strings.TrimRight(src[b.Start:b.End], "\n"))
				a.copiedAt[key] = c.Now()
				c.After(2 * time.Second)
			}
			if btn.build(c.Key("dl"), p, msgIcDownload, i18n.T("streamdown.downloadTable", "Download table")).Clicked() {
				a.msgSaveTable(msgTableCSV(d, i))
			}
		})
	}
}

// msgTableCSV is the table's cells as CSV, from their source text.
func msgTableCSV(d *parser.Document, i int) string {
	src := d.Source()
	var sb strings.Builder
	w := csv.NewWriter(&sb)
	for r := i + 1; r < d.Block(i).Next; r = d.Block(r).Next {
		var rec []string
		for cell := r + 1; cell < d.Block(r).Next; cell = d.Block(cell).Next {
			cb := d.Block(cell)
			rec = append(rec, strings.TrimSpace(src[cb.Start:cb.End]))
		}
		_ = w.Write(rec)
	}
	w.Flush()
	return sb.String()
}

// msgSaveTable asks where to save a table's CSV and writes it there.
func (a *App) msgSaveTable(data string) {
	parent := a.win
	go func() {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: parent, DefaultPath: "table.csv",
			Filters: []mygo.FileFilter{{Name: "CSV", Extensions: []string{"csv"}}}})
		if err == nil && path != "" {
			err = os.WriteFile(path, []byte(data), 0o644)
		}
		if err != nil {
			a.update(func() { a.showToast(err.Error()) })
		}
	}()
}
