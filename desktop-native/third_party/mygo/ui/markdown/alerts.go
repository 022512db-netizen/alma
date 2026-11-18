package markdown

// GitHub's alerts (> [!NOTE] …) and HTML's <details> disclosures, as
// GitHub shows them.

import (
	"html"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
)

// AlertKinds are the kinds of GitHub's alerts, in the order of
// Theme.Alert.
var AlertKinds = [5]string{"note", "tip", "important", "warning", "caution"}

var alertTitles = [5]string{"Note", "Tip", "Important", "Warning", "Caution"}

func lucideIcon(body string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">` + body + `</svg>`))
}

var (
	alertIcons = [5]*ui.SVG{
		lucideIcon(`<circle cx="12" cy="12" r="10"/><path d="M12 16v-4"/><path d="M12 8h.01"/>`),
		lucideIcon(`<path d="M15 14c.2-1 .7-1.7 1.5-2.5 1-.9 1.5-2.2 1.5-3.5A6 6 0 0 0 6 8c0 1 .2 2.2 1.5 3.5.7.7 1.3 1.5 1.5 2.5"/><path d="M9 18h6"/><path d="M10 22h4"/>`),
		lucideIcon(`<path d="M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z"/><path d="M12 7v2"/><path d="M12 13h.01"/>`),
		lucideIcon(`<path d="m21.73 18-8-14a2 2 0 0 0-3.48 0l-8 14A2 2 0 0 0 4 21h16a2 2 0 0 0 1.73-3"/><path d="M12 9v4"/><path d="M12 17h.01"/>`),
		lucideIcon(`<path d="M12 16h.01"/><path d="M12 8v4"/><path d="M15.312 2a2 2 0 0 1 1.414.586l4.688 4.688A2 2 0 0 1 22 8.688v6.624a2 2 0 0 1-.586 1.414l-4.688 4.688a2 2 0 0 1-1.414.586H8.688a2 2 0 0 1-1.414-.586l-4.688-4.688A2 2 0 0 1 2 15.312V8.688a2 2 0 0 1 .586-1.414l4.688-4.688A2 2 0 0 1 8.688 2z"/>`),
	}
	chevronIcon = lucideIcon(`<path d="m9 18 6-6-6-6"/>`)
)

// defaultAlertColors are GitHub's.
func defaultAlertColors(dark bool) [5]Color {
	if dark {
		return [5]Color{ui.Hex("#4493f8"), ui.Hex("#3fb950"), ui.Hex("#ab7df8"), ui.Hex("#d29922"), ui.Hex("#f85149")}
	}
	return [5]Color{ui.Hex("#0969da"), ui.Hex("#1a7f37"), ui.Hex("#8250df"), ui.Hex("#9a6700"), ui.Hex("#d1242f")}
}

func alertIndex(kind string) int {
	for k, a := range AlertKinds {
		if a == kind {
			return k
		}
	}
	return 0
}

// alert builds block quote i, alert b: a bar and a title of its color,
// then its blocks in the text's color.
func (st *viewState) alert(c *ui.Context, i int, b *parser.Block, base spanStyle) ui.Element {
	th := &st.th
	k := alertIndex(b.Alert)
	col := th.Alert[k]
	q := ui.Column(c).BorderStartWidth(th.QuoteBarWidth).BorderColor(col).PaddingStart(th.em(th.QuotePadding)).TextColor(th.Text)
	ui.MarkBlock(q, false) // blockquote (alma patch)
	return q.Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(th.em(0.45)).Children(func() {
			s := th.em(1)
			ui.Icon(c, alertIcons[k]).Size(s, s).TextColor(col)
			ui.Text(c, alertTitles[k]).FontSize(th.FontSize).FontWeight(th.StrongWeight).TextColor(col)
		})
		if i+1 < st.doc.Block(i).Next {
			ui.Column(c).Margin(th.em(0.4), 0, 0, 0).Children(func() { st.blocks(c, i, false, base) })
		}
	})
}

// detailsStart reports whether an HTML block's lines open a <details>.
func detailsStart(s string) bool {
	s = strings.ToLower(strings.TrimSpace(s))
	return strings.HasPrefix(s, "<details") && (len(s) == 8 || s[8] == '>' || s[8] == ' ' || s[8] == '\t' || s[8] == '\n')
}

// detailsDepth is how many more <details> s opens than it closes.
func detailsDepth(s string) int {
	s = strings.ToLower(s)
	return strings.Count(s, "<details") - strings.Count(s, "</details")
}

// detailsEnd returns the last of the siblings from first, before to, that
// the <details> block first opens holds: the one closing it (closed), or
// the last while it is being written.
func (st *viewState) detailsEnd(first, to int) int {
	last, _ := st.detailsSpan(first, to)
	return last
}

func (st *viewState) detailsSpan(first, to int) (last int, closed bool) {
	d := st.doc
	depth := 0
	last = first
	for j := first; j < to; j = d.Block(j).Next {
		last = j
		if d.Block(j).Kind == parser.HTMLBlock {
			depth += detailsDepth(d.Lines(j))
			if depth <= 0 {
				return j, true
			}
		}
	}
	return last, false
}

// detailsSummary splits a <details> block's first HTML into its
// summary's text and the text after it.
func detailsSummary(s string) (summary, rest string) {
	low := strings.ToLower(s)
	a := strings.Index(low, "<summary")
	if a < 0 {
		return "Details", stripTags(s[min(len(s), strings.Index(low, ">")+1):])
	}
	b := strings.Index(low[a:], ">")
	e := strings.Index(low, "</summary>")
	if b < 0 {
		return "Details", ""
	}
	b += a + 1
	if e < b {
		return strings.TrimSpace(stripTags(s[b:])), ""
	}
	return strings.TrimSpace(stripTags(s[b:e])), strings.TrimSpace(stripTags(s[e+len("</summary>"):]))
}

// stripTags drops the tags of s and decodes its entities.
func stripTags(s string) string {
	var sb strings.Builder
	for {
		i := strings.IndexByte(s, '<')
		if i < 0 {
			sb.WriteString(s)
			break
		}
		sb.WriteString(s[:i])
		j := strings.IndexByte(s[i:], '>')
		if j < 0 {
			break
		}
		s = s[i+j+1:]
	}
	return strings.TrimSpace(html.UnescapeString(sb.String()))
}

// detailsEase is the strong ease-out of what the reader starts.
var detailsEase = ui.CubicBezier(.23, 1, .32, 1)

// detailsBlock builds the <details> of blocks first to last, siblings
// before to: its summary, which opens and closes it, and the blocks
// within while open.
func (st *viewState) detailsBlock(c *ui.Context, first, last, to int, base spanStyle) ui.Element {
	d := st.doc
	th := &st.th
	b := d.Block(first)
	head := d.Lines(first)
	summary, rest := detailsSummary(head)
	if summary == "" {
		summary = "Details"
	}
	if st.details == nil {
		st.details = map[int]bool{}
	}
	open, ok := st.details[b.Start]
	if !ok {
		tag := strings.ToLower(head[:max(0, strings.IndexByte(head, '>'))])
		open = strings.Contains(tag, " open")
	}
	// The blocks within: those after the first, to the one closing it.
	from, end := b.Next, d.Block(last).Next
	if _, closed := st.detailsSpan(first, to); closed {
		end = last
	}
	box := ui.Column(c).AlignSelf(ui.Stretch)
	return box.Children(func() {
		btn := ui.ButtonBase(c).AlignSelf(ui.Start).AlignItems(ui.Center).Gap(th.em(0.35)).Label(summary)
		if btn.Clicked() {
			open = !open
			st.details[b.Start] = open
			c.Invalidate()
		}
		btn.Children(func() {
			s := th.em(0.85)
			ic := ui.Icon(c, chevronIcon).Size(s, s).TextColor(th.Muted)
			// Closed, it points along the line: to the left right to left.
			deg := float32(0)
			if c.Direction() == ui.RightToLeft {
				deg = 180
			}
			if open {
				deg = 90
			}
			ic.TransformOrigin(0.5, 0.5).Rotate(ic.AnimateWith("details", deg, 180*time.Millisecond, detailsEase))
			ui.Text(c, summary).FontSize(th.FontSize).FontWeight(500).TextColor(th.Text)
		})
		if !open {
			return
		}
		ui.Column(c).PaddingStart(th.em(1.2)).Margin(th.em(0.5), 0, 0, 0).Children(func() {
			if rest != "" {
				ui.Text(c, rest).FontSize(th.FontSize).TextColor(th.Text)
			}
			if from < end {
				st.blockRange(c, from, end, false, false, base)
			}
		})
	})
}
