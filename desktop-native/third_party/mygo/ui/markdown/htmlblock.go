package markdown

// HTML blocks as a browser shows them (alma patch): the HTML of a README
// (<div align="center">, <p>, <img>, <br>, <a href>, <h1>, <sub>) reads
// as content, not as its code, as Streamdown's rehype-raw shows it in
// the Electron app. A block's HTML becomes Markdown, which a view inside
// the document builds: containers unwrap (their align kept), <img> is an
// image, <br> a line break, <a href> a link, headings, lists and rules
// their own; the tags of formatting stay inline HTML, which text applies;
// other tags drop, keeping their text, and <script>, <style> and the
// like drop with it.

import (
	"html"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
)

// htmlSeg is a run of an HTML block's content with one alignment, as
// Markdown.
type htmlSeg struct {
	align ui.Align
	md    string
}

// htmlBlock is what an HTML block shows: its runs, the widths its
// images ask for by their addresses, and the alignments of the
// containers open after it, those earlier blocks opened included: a
// README's <div align="center"> often closes blocks later.
type htmlBlock struct {
	segs   []htmlSeg
	widths map[string]float32
	after  []ui.Align
}

// htmlTag is a tag of an HTML block.
type htmlTag struct {
	name    string
	closing bool
	self    bool
	attrs   map[string]string
	raw     string
}

// htmlContainers unwrap: their content shows in their place, as blocks.
var htmlContainers = map[string]bool{
	"div": true, "p": true, "center": true, "section": true, "article": true, "header": true, "footer": true,
	"main": true, "aside": true, "nav": true, "figure": true, "figcaption": true, "picture": true, "blockquote": true,
	"details": true, "table": true, "thead": true, "tbody": true, "tfoot": true, "tr": true, "td": true, "th": true,
	"dl": true, "dt": true, "dd": true, "address": true, "hgroup": true, "body": true, "html": true, "pre": true,
}

// htmlInline are the tags of formatting text applies (spanBuilder.inlineHTML).
var htmlInline = map[string]bool{
	"b": true, "strong": true, "i": true, "em": true, "u": true, "ins": true, "s": true, "del": true, "strike": true,
	"code": true, "kbd": true, "samp": true, "mark": true, "sub": true, "sup": true, "small": true, "cite": true,
	"dfn": true, "var": true, "abbr": true, "q": true, "time": true, "big": true, "data": true, "bdi": true, "bdo": true,
}

// htmlDropped drop with their content.
var htmlDropped = map[string]bool{
	"script": true, "style": true, "head": true, "title": true, "template": true, "noscript": true, "iframe": true,
	"object": true, "svg": true, "math": true, "select": true, "textarea": true, "button": true,
}

// htmlElements are the other elements of HTML a paragraph's inline HTML
// drops, keeping their text (spanBuilder.inlineHTML).
var htmlElements = func() map[string]bool {
	m := map[string]bool{
		"h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true, "hr": true, "ul": true, "ol": true,
		"li": true, "summary": true, "source": true, "video": true, "audio": true, "label": true, "caption": true,
		"colgroup": true, "col": true, "meta": true, "link": true, "picture": true, "track": true,
	}
	for k := range htmlContainers {
		m[k] = true
	}
	return m
}()

// htmlTokens splits s into text and tags; comments, doctypes and
// processing instructions drop.
func htmlTokens(s string) (out []any) {
	for len(s) > 0 {
		lt := strings.IndexByte(s, '<')
		if lt < 0 {
			out = append(out, s)
			break
		}
		if lt > 0 {
			out = append(out, s[:lt])
			s = s[lt:]
		}
		switch {
		case strings.HasPrefix(s, "<!--"):
			end := strings.Index(s, "-->")
			if end < 0 {
				return out
			}
			s = s[end+3:]
			continue
		case strings.HasPrefix(s, "<!") || strings.HasPrefix(s, "<?"):
			end := strings.IndexByte(s, '>')
			if end < 0 {
				return out
			}
			s = s[end+1:]
			continue
		}
		t, n, ok := htmlParseTag(s)
		if !ok && strings.IndexByte(s, '>') < 0 {
			// A tag still being written.
			return out
		}
		if !ok {
			out = append(out, "<")
			s = s[1:]
			continue
		}
		out = append(out, t)
		s = s[n:]
	}
	return out
}

// htmlParseTag reads the tag s begins with, and its length.
func htmlParseTag(s string) (htmlTag, int, bool) {
	var t htmlTag
	i := 1
	if i < len(s) && s[i] == '/' {
		t.closing = true
		i++
	}
	start := i
	for i < len(s) && (htmlAlnum(s[i]) || s[i] == '-' || s[i] == ':') {
		i++
	}
	if i == start || !htmlAlpha(s[start]) {
		return t, 0, false
	}
	t.name = strings.ToLower(s[start:i])
	for i < len(s) {
		for i < len(s) && htmlSpace(s[i]) {
			i++
		}
		if i >= len(s) {
			return t, 0, false
		}
		if s[i] == '>' {
			t.raw = s[:i+1]
			return t, i + 1, true
		}
		if s[i] == '/' {
			if i+1 < len(s) && s[i+1] == '>' {
				t.self = true
				t.raw = s[:i+2]
				return t, i + 2, true
			}
			i++
			continue
		}
		ks := i
		for i < len(s) && !htmlSpace(s[i]) && s[i] != '=' && s[i] != '>' && s[i] != '/' {
			i++
		}
		key := strings.ToLower(s[ks:i])
		for i < len(s) && htmlSpace(s[i]) {
			i++
		}
		val := ""
		if i < len(s) && s[i] == '=' {
			i++
			for i < len(s) && htmlSpace(s[i]) {
				i++
			}
			if i < len(s) && (s[i] == '"' || s[i] == '\'') {
				q := s[i]
				end := strings.IndexByte(s[i+1:], q)
				if end < 0 {
					return t, 0, false
				}
				val = s[i+1 : i+1+end]
				i += end + 2
			} else {
				vs := i
				for i < len(s) && !htmlSpace(s[i]) && s[i] != '>' {
					i++
				}
				val = s[vs:i]
			}
		}
		if key != "" {
			if t.attrs == nil {
				t.attrs = map[string]string{}
			}
			t.attrs[key] = html.UnescapeString(val)
		}
	}
	return t, 0, false
}

func htmlAlpha(b byte) bool { return b|0x20 >= 'a' && b|0x20 <= 'z' }
func htmlAlnum(b byte) bool { return htmlAlpha(b) || b >= '0' && b <= '9' }
func htmlSpace(b byte) bool { return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f' }

// htmlAlign is the alignment a container's attributes ask for.
func htmlAlign(t htmlTag, outer ui.Align) ui.Align {
	if t.name == "center" {
		return ui.Center
	}
	a := strings.ToLower(strings.TrimSpace(t.attrs["align"]))
	if st := strings.ToLower(t.attrs["style"]); a == "" && strings.Contains(st, "text-align") {
		for _, v := range []string{"center", "right", "left"} {
			if strings.Contains(st, "text-align:"+v) || strings.Contains(st, "text-align: "+v) {
				a = v
				break
			}
		}
	}
	switch a {
	case "center", "middle":
		return ui.Center
	case "right":
		return ui.End
	case "left":
		return ui.Start
	}
	return outer
}

// htmlMdEscape escapes the characters Markdown would read as its syntax in
// HTML's text.
var htmlMdEscape = strings.NewReplacer(
	`\`, `\\`, "`", "\\`", "*", `\*`, "_", `\_`, "[", `\[`, "]", `\]`, "#", `\#`, "!", `\!`,
	"|", `\|`, "~", `\~`, "$", `\$`, "<", `\<`, ">", `\>`, "+", `\+`, "-", `\-`, "=", `\=`,
)

// parseHTMLBlock makes the HTML of a block Markdown, given the alignments
// of the containers earlier blocks left open around it, innermost last.
func parseHTMLBlock(src string, outer []ui.Align) htmlBlock {
	var hb htmlBlock
	type open struct {
		name  string
		align ui.Align
	}
	outer = slices.Clone(outer)
	var stack []open
	cur := func() ui.Align {
		if len(stack) > 0 {
			return stack[len(stack)-1].align
		}
		return htmlStackAlign(outer)
	}
	align := cur()
	var line strings.Builder // the block being written
	prefix := ""             // a heading's or list item's marker
	var lines []string       // the blocks of the run, as Markdown
	flushes := 0
	flushLine := func() {
		flushes++
		text := strings.TrimSpace(line.String())
		line.Reset()
		for strings.HasSuffix(text, "\\\n") {
			text = strings.TrimSpace(strings.TrimSuffix(text, "\\\n"))
		}
		if text != "" && htmlHasText(text) {
			lines = append(lines, prefix+text)
		}
		prefix = ""
	}
	flushSeg := func() {
		flushLine()
		if len(lines) > 0 {
			hb.segs = append(hb.segs, htmlSeg{align: align, md: strings.Join(lines, "\n\n")})
			lines = nil
		}
	}
	setAlign := func(a ui.Align) {
		if a != align {
			flushSeg()
			align = a
		}
	}
	var lists []string // "ul" / "ol", innermost last
	type link struct {
		href    string
		pos     int // where its [ is in line
		flushes int // the lines written before it
	}
	var links []link // the open links
	drop := ""
	space := false
	for _, tok := range htmlTokens(src) {
		if text, ok := tok.(string); ok {
			if drop != "" {
				continue
			}
			// White space collapses, as HTML's does.
			words := strings.Fields(text)
			if len(words) == 0 {
				space = true
				continue
			}
			if (space || htmlSpace(text[0])) && line.Len() > 0 && !strings.HasSuffix(line.String(), "\n") {
				line.WriteByte(' ')
			}
			// Entities stay: Markdown reads them as HTML does.
			line.WriteString(htmlMdEscape.Replace(strings.Join(words, " ")))
			space = htmlSpace(text[len(text)-1])
			continue
		}
		t := tok.(htmlTag)
		if drop != "" {
			if t.closing && t.name == drop {
				drop = ""
			}
			continue
		}
		if htmlDropped[t.name] {
			if !t.closing && !t.self {
				drop = t.name
			}
			continue
		}
		if space && line.Len() > 0 {
			line.WriteByte(' ')
		}
		space = false
		switch {
		case t.name == "br":
			if line.Len() > 0 {
				line.WriteString("\\\n")
			}
		case t.name == "img":
			srcURL := strings.TrimSpace(t.attrs["src"])
			if srcURL == "" {
				line.WriteString(htmlMdEscape.Replace(t.attrs["alt"]))
				break
			}
			if w, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(t.attrs["width"]), "px"), 32); err == nil && w > 0 {
				if hb.widths == nil {
					hb.widths = map[string]float32{}
				}
				hb.widths[srcURL] = float32(w)
			}
			line.WriteString("![" + htmlMdEscape.Replace(t.attrs["alt"]) + "](<" + strings.ReplaceAll(srcURL, ">", "%3E") + ">)")
		case t.name == "a":
			if t.closing {
				if len(links) > 0 {
					l := links[len(links)-1]
					links = links[:len(links)-1]
					s := line.String()
					switch {
					case l.href == "":
					case l.flushes == flushes && l.pos < len(s) && htmlImagesOnly.MatchString(s[l.pos+1:]):
						// A linked badge or logo: its images, as a row of
						// images shows them.
						line.Reset()
						line.WriteString(s[:l.pos] + s[l.pos+1:])
					default:
						line.WriteString("](<" + strings.ReplaceAll(l.href, ">", "%3E") + ">)")
					}
				}
			} else if !t.self {
				href := strings.TrimSpace(t.attrs["href"])
				links = append(links, link{href: href, pos: line.Len(), flushes: flushes})
				if href != "" {
					line.WriteString("[")
				}
			}
		case htmlInline[t.name]:
			line.WriteString(t.raw)
		case len(t.name) == 2 && t.name[0] == 'h' && t.name[1] >= '1' && t.name[1] <= '6':
			flushLine()
			if t.closing {
				setAlign(cur())
			} else {
				setAlign(htmlAlign(t, cur()))
				prefix = strings.Repeat("#", int(t.name[1]-'0')) + " "
			}
		case t.name == "hr":
			flushLine()
			lines = append(lines, "---")
		case t.name == "ul" || t.name == "ol":
			flushLine()
			if t.closing {
				if len(lists) > 0 {
					lists = lists[:len(lists)-1]
				}
			} else if !t.self {
				lists = append(lists, t.name)
			}
		case t.name == "li":
			flushLine()
			if !t.closing {
				marker := "- "
				if len(lists) > 0 && lists[len(lists)-1] == "ol" {
					marker = "1. "
				}
				prefix = strings.Repeat("   ", max(len(lists)-1, 0)) + marker
			}
		case t.name == "summary":
			if t.closing {
				line.WriteString("</b>")
				flushLine()
			} else {
				flushLine()
				line.WriteString("<b>")
			}
		case htmlContainers[t.name]:
			flushLine()
			if t.self {
				break
			}
			if t.closing {
				// The innermost open one of its name closes, and those
				// inside it; one opened before the block is counted.
				k := len(stack) - 1
				for k >= 0 && stack[k].name != t.name {
					k--
				}
				if k < 0 {
					// One an earlier block opened.
					if len(stack) == 0 && len(outer) > 0 {
						outer = outer[:len(outer)-1]
						setAlign(cur())
					}
					break
				}
				stack = stack[:k]
				setAlign(cur())
			} else {
				a := htmlAlign(t, align)
				stack = append(stack, open{name: t.name, align: a})
				setAlign(a)
			}
		}
	}
	flushSeg()
	hb.after = outer
	for _, o := range stack {
		hb.after = append(hb.after, o.align)
	}
	return hb
}

// htmlHasText reports whether md, a line parseHTMLBlock wrote, has more
// than tags. A line of tags alone (a stray </summary> wrote "</b>") shows
// nothing, and kept it would read back as an HTML block making itself
// again, built inside itself until the stack ran out (Discord: nb5p).
func htmlHasText(md string) bool {
	for _, tok := range htmlTokens(md) {
		if s, ok := tok.(string); ok && strings.TrimSpace(s) != "" {
			return true
		}
	}
	return false
}

// htmlImagesOnly matches the Markdown of images alone, as parseHTMLBlock
// writes them.
var htmlImagesOnly = regexp.MustCompile(`^\s*(?:!\[(?:\\.|[^\]\\])*\]\(<[^>]*>\)\s*)+$`)

// htmlStackAlign is the alignment of the innermost container open.
func htmlStackAlign(stack []ui.Align) ui.Align {
	if len(stack) == 0 {
		return ui.Start
	}
	return stack[len(stack)-1]
}

// svgStart reports whether an HTML block is an svg element, which
// inlineSVG shows as its picture.
func svgStart(s string) bool {
	s = strings.TrimSpace(s)
	return len(s) > 4 && strings.EqualFold(s[:4], "<svg") && (s[4] == ' ' || s[4] == '>' || s[4] == '\n' || s[4] == '\t' || s[4] == '\r')
}

// htmlMaxNest is how deep HTML blocks' runs build inside one another.
const htmlMaxNest = 8

// htmlView builds the runs of an HTML block, each its Markdown in a view
// of its own inside the document, aligned.
func (st *viewState) htmlView(c *ui.Context, hb *htmlBlock) ui.Element {
	col := ui.Column(c).AlignSelf(ui.Stretch).Gap(st.th.em(st.th.BlockSpacing))
	return col.Children(func() {
		for k, s := range hb.segs {
			box := ui.Column(c.Key(k)).AlignSelf(ui.Stretch)
			if s.align != ui.Start {
				box.TextAlign(s.align)
			}
			if depth := st.nestDepth(); depth >= htmlMaxNest {
				// A run that keeps making HTML of its own: its text, not
				// another view inside this one.
				box.Children(func() { ui.Text(c, s.md).TextColor(st.th.Text) })
				continue
			}
			box.Children(func() { buildNested(c, s.md, st.o, s.align, hb.widths, st.nestDepth()+1) })
		}
	})
}
