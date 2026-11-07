package app

// Inline citations (ResponseWithCitations + rehypeCitations): a reply's
// [1], [2], [1,2], [1-3] that name its WebSearch results show as small
// round chips; clicking one opens the result's card above it.

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

const srcCiteScheme = "alma-cite:"

// srcPlainScheme marks an alma:// link a reply with search results shows
// as a plain link (ResponseWithCitations' ExternalLink).
const srcPlainScheme = "alma-plain:"

// srcMdOptions gives the reply's prose the src area's links: citation
// chips, reference chips and alma:// cards (called at the end of
// msgMarkdown, each time its options are derived).
func (a *App) srcMdOptions(p *theme.Palette, s *msgUIState) {
	st := a.srcS()
	st.pal = p
	s.prose.LinkObject = func(dest, text string, size float32) (markdown.InlineObject, bool) {
		switch {
		case strings.HasPrefix(dest, srcCiteScheme):
			return a.srcCiteObject(dest, text), true
		case strings.HasPrefix(dest, mzOccScheme), strings.HasPrefix(strings.ToLower(dest), "alma://"):
			return a.srcAlmaObject(dest, text, size)
		}
		return markdown.InlineObject{}, false
	}
	s.prose.LinkElement = func(dest string, l ui.Element) {
		switch {
		case strings.HasPrefix(dest, srcPlainScheme):
			a.srcPlainElement(strings.TrimPrefix(dest, srcPlainScheme), l)
		case strings.HasPrefix(dest, srcCiteScheme):
			a.srcCiteElement(dest, l)
		case strings.HasPrefix(dest, mzOccScheme), strings.HasPrefix(strings.ToLower(dest), "alma://"):
			a.srcAlmaElement(dest, l)
		}
	}
	a.mzThinkLinks(s) // mz_src.go: the thinking body's alma:// chips
}

// srcCiteText is the text a reply's text part shows: its citations as
// links to alma-cite:, labelled alma:// links titled once resolved. It is
// kept while the text, the message's results and the resolves hold.
func (a *App) srcCiteText(c *ui.Context, m *api.Message, key int, text string) string {
	s := a.srcS()
	s.ctx = c
	mc := a.srcCites(m)
	var sig uint64
	if mc != nil {
		sig = mc.sig
	}
	k := srcTextKey{m.ID, key}
	e := s.texts[k]
	if e != nil && e.in == text && e.sig == sig && e.gen == s.gen {
		return e.out
	}
	out := text
	if mc != nil && len(mc.byIndex) > 0 {
		out = srcRewriteCites(out, m.ID, mc.byIndex)
	}
	switch {
	case !strings.Contains(out, "alma://"):
	case mc != nil && len(mc.results) > 0:
		// ResponseWithCitations' links are ExternalLink: an alma:// link
		// there is a plain link, not a chip or a card.
		out = strings.NewReplacer("](alma://", "]("+srcPlainScheme+"alma://", "<alma://", "<"+srcPlainScheme+"alma://").Replace(out)
	default:
		out = a.mzTagAlma(a.srcRewriteAlma(out), m.ID+"."+strconv.Itoa(key)) // mz_src.go
	}
	if e == nil {
		e = &srcText{}
		s.texts[k] = e
	}
	e.in, e.out, e.sig, e.gen = text, out, sig, s.gen
	return out
}

// srcRewriteCites turns each citation outside code and links into one
// link per known number: [n](alma-cite:<msg>/<n>/<occurrence>).
func srcRewriteCites(text, msgID string, known map[int]*srcResult) string {
	if !strings.Contains(text, "[") {
		return text
	}
	orig := text
	var b strings.Builder
	occ := 0
	fence := ""
	changed := false
	for len(text) > 0 {
		nl := strings.IndexByte(text, '\n')
		line := text
		if nl >= 0 {
			line = text[:nl+1]
		}
		text = text[len(line):]
		t := strings.TrimLeft(line, " ")
		switch {
		case fence != "":
			if strings.HasPrefix(t, fence) {
				fence = ""
			}
			b.WriteString(line)
			continue
		case strings.HasPrefix(t, "```"):
			fence = "```"
			b.WriteString(line)
			continue
		case strings.HasPrefix(t, "~~~"):
			fence = "~~~"
			b.WriteString(line)
			continue
		}
		i := 0
		for i < len(line) {
			ch := line[i]
			switch ch {
			case '`':
				n := 0
				for i+n < len(line) && line[i+n] == '`' {
					n++
				}
				run := line[i : i+n]
				if j := strings.Index(line[i+n:], run); j >= 0 {
					b.WriteString(line[i : i+n+j+n])
					i += n + j + n
				} else {
					b.WriteString(run)
					i += n
				}
				continue
			case ']':
				// A link's destination is left as it is.
				if i+1 < len(line) && line[i+1] == '(' {
					if j := strings.IndexByte(line[i:], ')'); j >= 0 {
						b.WriteString(line[i : i+j+1])
						i += j + 1
						continue
					}
				}
			case '[':
				if end, nums, ok := srcCiteAt(line, i, known); ok {
					for _, n := range nums {
						occ++
						b.WriteString("[")
						b.WriteString(strconv.Itoa(n))
						b.WriteString("](")
						b.WriteString(srcCiteScheme)
						b.WriteString(msgID)
						b.WriteString("/")
						b.WriteString(strconv.Itoa(n))
						b.WriteString("/")
						b.WriteString(strconv.Itoa(occ))
						b.WriteString(")")
					}
					changed = true
					i = end
					continue
				}
			}
			b.WriteByte(ch)
			i++
		}
	}
	if !changed {
		return orig
	}
	return b.String()
}

// srcCiteAt reads a citation at line[i] ('['): \[(\d+(\s*[-,]\s*\d+)*)\]
// not followed by '(', and returns where it ends and its known numbers.
func srcCiteAt(line string, i int, known map[int]*srcResult) (int, []int, bool) {
	j := i + 1
	digits := func() (int, bool) {
		k := j
		for j < len(line) && line[j] >= '0' && line[j] <= '9' {
			j++
		}
		if j == k || j-k > 6 {
			return 0, false
		}
		n, _ := strconv.Atoi(line[k:j])
		return n, true
	}
	spaces := func() {
		for j < len(line) && (line[j] == ' ' || line[j] == '\t') {
			j++
		}
	}
	first, ok := digits()
	if !ok {
		return 0, nil, false
	}
	nums := []int{first}
	seps := []byte{}
	for {
		k := j
		spaces()
		if j < len(line) && (line[j] == ',' || line[j] == '-') {
			sep := line[j]
			j++
			spaces()
			n, ok := digits()
			if !ok {
				return 0, nil, false
			}
			nums = append(nums, n)
			seps = append(seps, sep)
			continue
		}
		j = k
		break
	}
	if j >= len(line) || line[j] != ']' {
		return 0, nil, false
	}
	j++
	if j < len(line) && line[j] == '(' {
		return 0, nil, false
	}
	// citationIndices: "a-b" alone is a range; else the comma list (a
	// "3-5" within one reads as 3).
	var out []int
	if len(nums) == 2 && len(seps) == 1 && seps[0] == '-' {
		for n := nums[0]; n <= nums[1] && n-nums[0] < 1000; n++ {
			if known[n] != nil {
				out = append(out, n)
			}
		}
	} else {
		for k, n := range nums {
			if k > 0 && seps[k-1] == '-' {
				continue
			}
			if known[n] != nil {
				out = append(out, n)
			}
		}
	}
	if len(out) == 0 {
		return 0, nil, false
	}
	return j, out, true
}

// srcCiteRef reads an alma-cite: destination.
func srcCiteRef(dest string) (msgID string, n int) {
	rest := strings.TrimPrefix(dest, srcCiteScheme)
	parts := strings.Split(rest, "/")
	if len(parts) < 2 {
		return "", 0
	}
	n, _ = strconv.Atoi(parts[1])
	return parts[0], n
}

// The chip: size-5 rounded-full text-xs font-medium bg-primary/10
// text-primary hover:bg-primary/20 -translate-y-0.5 ml-1, standing on the
// line as an inline-flex box does (its text's baseline on the line's).
const (
	srcCiteSize   = 16.25
	srcCiteMargin = 3.25
	srcCiteLift   = 1.625
	srcCiteAscent = 11.6 // the box's top to its number's baseline
)

func (a *App) srcCiteObject(dest, text string) markdown.InlineObject {
	s := a.srcS()
	label := text
	return markdown.InlineObject{
		Width:  srcCiteMargin + srcCiteSize,
		Height: srcCiteAscent,
		Depth:  srcCiteSize - srcCiteAscent,
		Draw: func(p *ui.Painter, r ui.Rect) {
			pal := s.pal
			if pal == nil {
				return
			}
			box := ui.Rect{X: r.X + srcCiteMargin, Y: r.Y - srcCiteLift, W: srcCiteSize, H: srcCiteSize}
			p.Fill(box, pal.Primary.Alpha(.1+.1*s.hov[dest]), srcCiteSize/2)
			sp := ui.Span{Text: label, Size: textXs, Weight: 500, Color: pal.Primary}
			w, h := p.MeasureText(0, sp)
			p.RichText(box.X+(box.W-w)/2, box.Y+(box.H-h)/2, 0, sp)
		},
	}
}

type srcHovKey struct{}

// srcCiteElement records a chip's element: its hover for the paint, the
// popover's anchor, and its click, which toggles the popover.
func (a *App) srcCiteElement(dest string, l ui.Element) {
	s := a.srcS()
	s.anchors[dest] = l
	v := float32(0)
	if l.Hovered() {
		v = 1
	}
	s.hov[dest] = fadeValue(l, srcHovKey{}, v, hoverDuration)
	l.Cursor(ui.CursorPointer)
	if !l.Clicked() {
		return
	}
	if s.cite.open && s.cite.dest == dest {
		s.cite.open = false
		return
	}
	msgID, n := srcCiteRef(dest)
	mc := s.cites[msgID]
	if mc == nil || mc.byIndex[n] == nil {
		return
	}
	if s.cite.dest != dest {
		s.cite.pres = presence{}
	}
	s.cite.dest, s.cite.open, s.cite.item = dest, true, *mc.byIndex[n]
}

// srcCitePopover is the open chip's card: side top, align start,
// sideOffset 4, w-80 p-0 — the favicon and host, the title (2 lines) and
// the cleaned preview (3 lines); clicking it opens the page.
func (a *App) srcCitePopover(c *ui.Context, p *theme.Palette) {
	s := a.srcS()
	cp := &s.cite
	if cp.dest == "" {
		return
	}
	anchor, seen := s.anchors[cp.dest]
	if !seen {
		// The chip scrolled away (or its message did): the card goes too.
		cp.open, cp.dest, cp.pres = false, "", presence{}
		return
	}
	open := cp.open
	shown := cp.pres.shown(open)
	if !shown {
		cp.dest = ""
		return
	}
	it := cp.item
	ui.PopoverBase(c, anchor, &shown, func(panel ui.Element) {
		panel.AttachTo(anchor, ui.AnchorTopStart, ui.AnchorBottomStart).Margin(0, 0, 4, srcCiteMargin) // the trigger is past ml-1
		cp.pres.radix(panel, open, 0, slide, 0, 1)
		panel.Width(260).Radius(radiusMd).Background(p.Popover).Border(1, p.Border).
			Shadow(0, 4, 6, -1, ui.RGBA(0, 0, 0, 0.1)).Shadow(0, 2, 4, -2, ui.RGBA(0, 0, 0, 0.1))
		panel.Children(func() {
			body := ui.ButtonBase(c).FillWidth().Padding(9.75).Radius(radiusMd).Label(it.Title).Cursor(ui.CursorPointer)
			if body.Hovered() {
				body.Background(p.Muted.Alpha(.5))
			}
			body.Transition(colorFade(hoverDuration))
			body.Children(func() {
				ui.Column(c).FillWidth().Children(func() {
					ui.Row(c).FillWidth().Gap(6.5).AlignItems(ui.Center).Margin(0, 0, 6.5, 0).Children(func() {
						a.srcFavicon(c, it.URL, 13)
						ui.Text(c, srcHostname(it.URL)).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).
							SingleLine().Grow(1).MinWidth(0).Unselectable()
					})
					ui.Text(c, it.Title).FontSize(textSm).LineHeight(1.25).FontWeight(500).TextColor(p.Foreground).
						MaxLines(2).Margin(0, 0, 3.25, 0).Unselectable()
					prev := it.Summary
					if prev == "" {
						prev = it.Snippet
					}
					if prev = srcCleanCitationText(prev); prev != "" {
						ui.Text(c, srcClip(prev, 600)).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).
							MaxLines(3).Unselectable()
					}
				})
			})
			if body.Clicked() && open {
				a.mxOpenHTTP(it.URL, c.Modifiers())
			}
		})
		if open && (panel.PressedOutside() || panel.OverlayShortcut(0, ui.KeyEscape)) {
			cp.open = false
		}
	})
}

// srcClip cuts s to at most n runes: a preview never lays out a page.
func srcClip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	i, k := 0, 0
	for i < len(s) && k < n {
		_, w := utf8.DecodeRuneInString(s[i:])
		i += w
		k++
	}
	return s[:i]
}
