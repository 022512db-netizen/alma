package app

// The assistant's prose as `.alma-prose` + Streamdown render it: 1.3em
// headings at 600 with 1.5rem/0.5rem around them, inline code as plain
// monospace (no pill), and full-width tables with the copy/download
// toolbar above them.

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

// msgProseTheme turns th (a copy of a.md's) into the .alma-prose look.
func msgProseTheme(th *markdown.Theme, p *theme.Palette) {
	sizes := [6]float32{1.5, 1.3, 1.15, 1, 1, 1}
	for i := range th.Headings {
		th.Headings[i] = markdown.HeadingStyle{Size: sizes[i], Weight: 600, Color: p.Foreground, Top: 1.5, Bottom: .5, LineHeight: 1.3}
	}
	// AsyncCode: font-mono 0.9em text-foreground/85, no background.
	th.Code = p.Foreground.Alpha(.85)
	th.CodeBackground = ui.Color{R: 1} // transparent, but set
	th.CodeSize = .9
	// Streamdown's table: w-full border, thead bg-muted/80, tbody
	// bg-muted/40 divide-y, cells px-4 py-2 text-sm, no column lines.
	th.TableFill, th.TableNoColumnLines = true, true
	th.TableBorder = p.Border
	th.TableHeader = p.Muted.Alpha(.8)
	th.TableBody = p.Muted.Alpha(.4)
	th.TableCellPadding = [2]float32{1, .5}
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

// msgTableBlock is Streamdown's table controls: copy and download,
// right-aligned above the table, which the default block builds below.
func (a *App) msgTableBlock(p *theme.Palette) func(c *ui.Context, d *parser.Document, i int) bool {
	return func(c *ui.Context, d *parser.Document, i int) bool {
		b := d.Block(i)
		if b.Kind != parser.Table || b.Open {
			return false
		}
		src := d.Source()
		key := "table:" + itoa(b.Start) + ":" + itoa(len(src))
		btn := ghostIcon{w: 20.5, radius: radiusSm, icon: 14, fg: p.MutedForeground, hoverBg: ui.Color{R: 1}, hoverFg: p.Foreground}
		ui.Row(c.Key(key)).Justify(ui.End).Gap(3.25).Margin(0, 0, 9, 0).Children(func() {
			icon := luCopy
			if t := a.copiedAt[key]; !t.IsZero() && c.Now().Sub(t) < 2*time.Second {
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
		return false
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
