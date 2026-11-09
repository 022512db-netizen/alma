package app

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// mzURefScheme is a user bubble's inline reference chip in its markdown:
// mz-uref:<n>:<state>:<message>|<alma uri>.
const mzURefScheme = "mz-uref:"

// mzUserMD is the user bubble's markdown options and its text cache.
type mzUserMD struct {
	o                markdown.Options
	ready, dark, dol bool
	x2gen            int // x2_codetheme.go: a base46 change rebuilds
	lh               float32
	texts            map[string]*mzText
	labels           map[string]string
}

// mzUserBubble is MessageContent for a user message: one bubble (flex
// flex-col overflow-clip rounded-[24px_4px_24px_24px] px-4 py-3
// bg-[var(--chat-user-bg)] max-w-80%) holding its parts in order, the
// text first as markdown with its inline chips, sent quote and system
// notes, then its attachments below it. It returns the text Copy writes
// ("" when the bubble drew system reminders: mxCopyText falls back).
func (a *App) mzUserBubble(c *ui.Context, p *theme.Palette, ts *threadState, m *api.Message) string {
	full := messageText(m)
	q, rest := msgParseQuote(full)
	rest = msgStripHidden(rest)
	var txt string
	switch {
	case strings.Contains(full, "<system-reminder>"):
	case q != nil:
		txt = rest
	default:
		txt = msgStripHidden(full)
	}
	voice, hasVoice := m.Voice() // vc_voice.go
	draws := hasVoice
	for k := range m.Message.Parts {
		pt := &m.Message.Parts[k]
		if pt.Type == "file" || pt.Type == "text" && strings.TrimSpace(msgStripHidden(pt.Text)) != "" {
			draws = true
			break
		}
	}
	if !draws {
		return txt
	}
	bubble := a.mpUserBubble(c, m, ui.Column(c).Padding(9.75, 13).Radius(24, 4, 24, 24).Background(p.ChatUserBg).TextColor(p.ChatUserFg).
		MaxWidthPercent(80).Clip()) // mp_messages.go: floatIn
	w3Bubble(bubble, p) // w3_retro.go
	bubble.Children(func() {
		if hasVoice {
			// The voice note: its capsule, the transcript under it in
			// smaller, secondary text.
			a.vcCapsule(c, p, m, voice, true)
			if t := strings.TrimSpace(txt); t != "" {
				ui.Text(c.Key("vc:t"), t).FontSize(textSm).LineHeight(lhSm).TextColor(w3UserFg(p).Alpha(.72)).Margin(6.5, 0, 0, 0)
			}
		}
		for k := range m.Message.Parts {
			pt := &m.Message.Parts[k]
			switch pt.Type {
			case "text":
				if !hasVoice {
					a.mzUserTextPart(c.Key(fmt.Sprint(m.ID, ":t", k)), p, m, k, pt.Text)
				}
			case "file":
				a.msgFilePart(c, p, ts, m, k)
			}
		}
		a.mpUserSheen(c, m, bubble) // mp_messages.go
	})
	return txt
}

// mzUserTextPart is one text part as ChatMessageCard renders it: its
// leading <quote> as UserMessageQuote, then (Appshot and picked-element
// blocks hidden) its system reminders as notes, picked-element cards or
// the image edit card, the rest as markdown.
func (a *App) mzUserTextPart(c *ui.Context, p *theme.Palette, m *api.Message, k int, text string) {
	q, rest := msgParseQuote(text)
	rest = msgStripHidden(rest)
	if q == nil && strings.TrimSpace(rest) == "" {
		return
	}
	qkey := "uq:" + m.ID
	if k > 0 {
		qkey += ":" + strconv.Itoa(k)
	}
	segs := []msgSeg{{text: rest}}
	rem := strings.Contains(rest, "<system-reminder>")
	if rem {
		segs = msgSplitReminders(rest)
	}
	var edit *msgImageEditMeta
	for _, sg := range segs {
		if sg.reminder {
			if edit = msgParseImageEdit(sg.text); edit != nil {
				break
			}
		}
	}
	// No gap: origin's segments are plain blocks; the note's my-1.5 and
	// the picked card's my-2 space them.
	col := ui.Column(c)
	col.Children(func() {
		if q != nil {
			ui.Column(c.Key("q")).FillWidth().Children(func() { a.msgUserQuoteCard(c, p, qkey, q) })
		}
		if edit != nil {
			title := i18n.T("chat.imageAnnotate.button", "Annotate & Edit")
			if edit.mermaid {
				title = i18n.T("chat.mermaidAnnotate.cardTitle", "Diagram edit")
			}
			a.msgImageEditCard(c, p, edit, title)
			return
		}
		var mg float32 // r1_reminders.go: the last block's bottom margin, collapsed as CSS does
		for i, sg := range segs {
			cc := c.Key(fmt.Sprint(m.ID, "seg", k, ":", i))
			switch {
			case !sg.reminder:
				if t := strings.TrimSpace(sg.text); t != "" {
					ui.Column(cc).Children(func() { a.mzUserMarkdown(c, p, m, k, i, t) })
					mg = 0
				}
			case msgParsePicked(sg.text) != nil:
				ui.Column(cc).Margin(r1RemCollapse(&mg, r1RemPickedMargin), 0, 0, 0).Children(func() { a.msgPickedCard(c, p, msgParsePicked(sg.text)) })
			default:
				ui.Column(cc).Margin(r1RemCollapse(&mg, r1RemNoteMargin), 0, 0, 0).Children(func() { a.msgReminderNote(c, p, m.ID+":"+strconv.Itoa(i), sg.text) })
			}
		}
	})
}

// mzUserMarkdown renders text as renderUserText does: ReactMarkdown with
// remark-gfm, remark-breaks and remark-math under preflight (plain
// headings and lists), its @[label](alma://…) tokens as inline chips.
func (a *App) mzUserMarkdown(c *ui.Context, p *theme.Palette, m *api.Message, part, seg int, text string) {
	o := a.mzUserOptions(p)
	a.srcS().ctx = c
	u := &a.mzS().user
	key := m.ID + ":" + strconv.Itoa(part) + ":" + strconv.Itoa(seg)
	gen := a.srcS().gen
	e := u.texts[key]
	if e == nil || e.in != text || e.gen != gen {
		e = &mzText{in: text, out: a.w4UserLinks(m, a.mzUserSource(m.ID, text)), gen: gen} // w4_userlinks.go
		u.texts[key] = e
	}
	markdown.View(c, e.out, o)
}

// mzUserSource is the markdown a user text renders: chips as mz-uref
// links between their trimmed neighbours (each segment of mixed content
// is its own trimmed span), every line break kept (remark-breaks).
func (a *App) mzUserSource(msgID, text string) string {
	if strings.Contains(text, "@[") {
		segs := srcUserSegments(text)
		if len(segs) > 1 || len(segs) == 1 && segs[0].uri != "" {
			var b strings.Builder
			n := 0
			for _, sg := range segs {
				if sg.uri == "" {
					b.WriteString(strings.TrimSpace(sg.text))
					continue
				}
				n++
				b.WriteString("[")
				b.WriteString(pjEscapeLabel(sg.label))
				b.WriteString("](")
				b.WriteString(mzURefScheme)
				b.WriteString(strconv.Itoa(n))
				b.WriteByte(':')
				b.WriteString(a.mzRefState(sg.uri))
				b.WriteByte(':')
				b.WriteString(msgID)
				b.WriteByte('|')
				b.WriteString(sg.uri)
				b.WriteString(")")
			}
			text = b.String()
		}
	}
	return mzBreaks(text)
}

// mzBreaks is remark-breaks: a line break within a paragraph is a hard
// break. Fenced code keeps its lines as they are.
func mzBreaks(text string) string {
	if !strings.Contains(text, "\n") {
		return text
	}
	lines := strings.Split(text, "\n")
	fence := false
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
			fence = !fence
			continue
		}
		if fence || t == "" || i == len(lines)-1 || strings.HasSuffix(l, "  ") || strings.HasSuffix(l, "\\") {
			continue
		}
		lines[i] = l + "  "
	}
	return strings.Join(lines, "\n")
}

// mzURef parses a chip destination: its hover key, URI and label key.
func mzURef(dest string) (key, uri string, ok bool) {
	rest, ok := strings.CutPrefix(dest, mzURefScheme)
	if !ok {
		return "", "", false
	}
	head, uri, ok := strings.Cut(rest, "|")
	if !ok {
		return "", "", false
	}
	f := strings.SplitN(head, ":", 3)
	if len(f) != 3 {
		return "", "", false
	}
	// The key srcUserText used: u:<message>:<uri>:<n>.
	return "u:" + f[2] + ":" + uri + ":" + f[0], uri, true
}

// mzUserOptions derives the bubble's markdown options from the app's:
// 13px at the density's line height in --chat-user-fg; p
// [&:not(:first-child)]:mt-2; strong font-semibold; code rounded bg-muted
// text-foreground px-1.5 py-0.5 font-mono text-sm; links text-current
// underline.
func (a *App) mzUserOptions(p *theme.Palette) *markdown.Options {
	s := a.msgMarkdown(p)
	u := &a.mzS().user
	lh := czDenLH()
	if u.ready && u.dark == p.Dark && u.dol == s.mdDollar && u.lh == lh && u.o.Theme != nil && u.o.Theme.Text == w3UserFg(p) && u.x2gen == a.x2ThemeGen(p) { // w3: + retro fg; x2: base46 gen
		return &u.o
	}
	u.ready, u.dark, u.dol, u.lh = true, p.Dark, s.mdDollar, lh
	u.x2gen = a.x2ThemeGen(p)
	if u.texts == nil {
		u.texts = map[string]*mzText{}
		u.labels = map[string]string{}
	}
	o := &u.o
	msgCopyOptions(o, &a.md)
	o.Extensions = s.prose.Extensions
	o.ShareSelection = s.prose.ShareSelection
	o.OnLink, o.OnLinkClick = s.prose.OnLink, s.prose.OnLinkClick
	o.Reveal = nil
	o.Block = nil
	a.x1TxReplace(p, o, a.x1TxOwnerID) // x1_translate.go: translations in place
	th := *a.md.Theme
	const none = 1e-4 // a zero takes the theme default
	fg := w3UserFg(p) // w3_retro.go: p.ChatUserFg, dark on the retro bubbles
	th.FontSize = textBody
	th.LineHeight = lh
	th.Text, th.Strong, th.Link, th.Marker = fg, fg, fg, ui.Transparent
	th.StrongWeight, th.LinkWeight = 600, 400
	th.BlockSpacing = 6.5 / textBody
	th.Code, th.CodeBackground, th.CodeSize = p.Foreground, p.Muted, textSm/textBody
	fb1UserMd(&th, p) // fb1_markdown.go
	for i := range th.Headings {
		th.Headings[i] = markdown.HeadingStyle{Size: 1, Weight: 400, Color: fg, Top: none, Bottom: none}
	}
	th.InsideMarkers = true
	th.ListPadding, th.ListItemPadding, th.NestedListIndent, th.NestedListSpacing = none, none, none, none
	th.QuoteBar, th.QuoteText, th.QuoteBarWidth, th.QuoteItalic = ui.Transparent, fg, none, false
	o.Theme = &th
	o.Math = func(c *ui.Context, tex string) { msgMathBlock(c, tex, textBody, fg, p.MutedForeground, theme.FontMono) }
	o.InlineMath = msgInlineMath(fg)
	o.LinkIcon, o.LinkLabel = nil, nil
	o.LinkObject = func(dest, text string, size float32) (markdown.InlineObject, bool) {
		key, uri, ok := mzURef(dest)
		if !ok {
			return markdown.InlineObject{}, false
		}
		st := a.srcS()
		ch := a.srcChipOf(uri, text)
		g := a.srcChipGeom(&ch, size)
		u.labels[key] = ch.label
		return markdown.InlineObject{Width: g.w, Height: g.ascent, Depth: g.h - g.ascent, Draw: func(pa *ui.Painter, r ui.Rect) {
			if st.pal == nil {
				return
			}
			srcPaintChip(pa, st.pal, r, &ch, &g, st.pal.ChatUserFg, st.hov[key])
		}}, true
	}
	o.LinkElement = func(dest string, l ui.Element) {
		if key, uri, ok := mzURef(dest); ok {
			l.Cursor(ui.CursorPointer)
			a.srcChipElement(key, uri, u.labels[key], l)
			return
		}
		l.Underline()
	}
	a.w4UserLinkOptions(p, o) // w4_userlinks.go: skill badges, path links
	return o
}
