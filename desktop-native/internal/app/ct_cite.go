package app

import (
	"encoding/json"
	"strings"
	"time"
	"unicode"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// Cite: Quote on a selection in a message puts that passage in the
// composer and on the next turn (after T3Code's quote card, 1a8ecc64b).
//
// It rides a reply: metadata.replyTo points at the source message with the
// passage as its excerpt, so the model reads it in front of the turn
// (replyContextText) and clients that know nothing of cites show it as an
// ordinary reply quote. metadata.cite adds what the card needs: the
// passage as selected and a little of the text either side of it. The
// server keeps metadata it does not know as it came.
//
// The card is an inset block in the bubble (and in the composer while
// pending): "…context" muted, the passage at full contrast on a soft chip,
// "context…" muted, two lines at most. A click scrolls to the source and
// marks the passage in it for a moment.

// msgCite is metadata.cite.
type msgCite struct {
	MessageID string `json:"messageId"`
	ThreadID  string `json:"threadId,omitempty"`
	Text      string `json:"text"`
	// Prefix and Suffix are the text before and after the passage in its
	// paragraph, whitespace collapsed, with "…" where they were cut.
	Prefix string `json:"prefix,omitempty"`
	Suffix string `json:"suffix,omitempty"`
}

const (
	ctContextRunes = 40   // context kept either side of the passage
	ctTextMax      = 2000 // runes of the passage kept
)

var ctSpace = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ", "\t", " ")

// ctFlat is s on one line, runs of whitespace as one space.
func ctFlat(s string) string {
	s = ctSpace.Replace(s)
	var b strings.Builder
	sp := false
	for _, r := range s {
		if unicode.IsSpace(r) {
			if !sp {
				b.WriteByte(' ')
			}
			sp = true
			continue
		}
		sp = false
		b.WriteRune(r)
	}
	return b.String()
}

// ctWordRune is a rune a cut must not split: letters and digits of the
// scripts that space their words (CJK text breaks anywhere).
func ctWordRune(r rune) bool {
	if unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul) {
		return false
	}
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'
}

// ctPrefix is the last n runes or so of before, from a word's start.
func ctPrefix(before string, n int) string {
	r := []rune(ctFlat(before))
	if len(r) <= n {
		return strings.TrimLeft(string(r), " ")
	}
	cut := len(r) - n
	if ctWordRune(r[cut-1]) && ctWordRune(r[cut]) {
		for i := cut; i < len(r); i++ {
			if r[i] == ' ' {
				cut = i + 1
				break
			}
		}
	}
	s := strings.TrimLeft(string(r[cut:]), " ")
	if s == "" { // one long word (a path, a URL): cut it after all
		s = strings.TrimLeft(string(r[len(r)-n:]), " ")
	}
	if s == "" {
		return ""
	}
	return "…" + s
}

// ctSuffix is the first n runes or so of after, to a word's end.
func ctSuffix(after string, n int) string {
	r := []rune(ctFlat(after))
	if len(r) <= n {
		return strings.TrimRight(string(r), " ")
	}
	cut := n
	if ctWordRune(r[cut-1]) && ctWordRune(r[cut]) {
		for i := cut - 1; i > 0; i-- {
			if r[i] == ' ' {
				cut = i
				break
			}
		}
	}
	s := strings.TrimRight(string(r[:cut]), " ")
	if s == "" { // one long word: cut it after all
		s = strings.TrimRight(string(r[:n]), " ")
	}
	if s == "" {
		return ""
	}
	return s + "…"
}

// ctContext is the context of a selection: the text before it in its
// first paragraph and after it in its last.
func ctContext(parts []ui.SelectedText) (prefix, suffix string) {
	if len(parts) == 0 {
		return "", ""
	}
	first, last := parts[0], parts[len(parts)-1]
	fr, lr := []rune(first.Text), []rune(last.Text)
	s := min(max(first.Start, 0), len(fr))
	e := min(max(last.End, 0), len(lr))
	return ctPrefix(string(fr[:s]), ctContextRunes), ctSuffix(string(lr[e:]), ctContextRunes)
}

// ctBuild is the reply a Quote of text (the selection's parts) in message
// id of thread ts makes, its cite on it; nil when the message can't be
// replied to.
func ctBuild(ts *threadState, id, text string, parts []ui.SelectedText) *n3aReplyTo {
	if ts == nil || ts.data == nil {
		return nil
	}
	idx := indexOf(ts.data.Messages, id)
	if idx < 0 {
		return nil
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	rt := n3aBuildReplyTo(ts.id, &ts.data.Messages[idx], text)
	if rt == nil {
		return nil
	}
	if r := []rune(text); len(r) > ctTextMax {
		text = string(r[:ctTextMax-1]) + "…"
	}
	pre, suf := ctContext(parts)
	rt.cite = &msgCite{MessageID: rt.MessageID, ThreadID: ts.id, Text: text, Prefix: pre, Suffix: suf}
	return rt
}

// msgCiteOf is a row's metadata.cite, or nil (none, or not well formed).
func msgCiteOf(m *api.Message) *msgCite {
	raw, ok := m.Metadata.Extra["cite"]
	if !ok {
		return nil
	}
	var ct msgCite
	if json.Unmarshal(raw, &ct) != nil {
		return nil
	}
	ct.MessageID = strings.TrimSpace(ct.MessageID)
	if ct.MessageID == "" || len(ct.MessageID) > 200 || strings.TrimSpace(ct.Text) == "" {
		return nil
	}
	return &ct
}

// ctUserCite is the cite a user row shows in its bubble: its own, when
// the reply it makes (if any) points at the same message.
func ctUserCite(m *api.Message) *msgCite {
	if m.Role() != "user" {
		return nil
	}
	ct := msgCiteOf(m)
	if ct == nil {
		return nil
	}
	if rt := n3aMsgReplyTo(m); rt != nil && rt.MessageID != ct.MessageID {
		return nil
	}
	return ct
}

// ctSpans is the card's text: context muted, the passage at full
// contrast on a chip.
func ctSpans(ct *msgCite, fg ui.Color, dark bool) []ui.Span {
	muted := fg.Alpha(.5)
	chip := fg.Alpha(.09)
	if dark {
		muted, chip = fg.Alpha(.5), fg.Alpha(.13)
	}
	var out []ui.Span
	if ct.Prefix != "" {
		out = append(out, ui.Span{Text: ct.Prefix, Color: muted})
	}
	out = append(out, ui.Span{Text: ctFlat(strings.TrimSpace(ct.Text)), Color: fg, Background: chip, Radius: 3.25, BackgroundPadding: 1})
	if ct.Suffix != "" {
		out = append(out, ui.Span{Text: ct.Suffix, Color: muted})
	}
	return out
}

// ctCardBg is the card's inset: a shade darker than what it sits on.
func ctCardBg(p *theme.Palette, hovered bool) ui.Color {
	a := float32(.055)
	if p.Dark {
		a = .22
	}
	if hovered {
		a *= 1.6
	}
	return ui.RGBA(0, 0, 0, a)
}

// ctCard draws a cite: an inset rounded block, the passage in its
// context, two lines at most. A click jumps to the source when it is
// listed; the element is returned for its caller's margins.
func (a *App) ctCard(c *ui.Context, p *theme.Palette, ts *threadState, key string, ct *msgCite, fg ui.Color) ui.Element {
	listed := ts != nil && ts.data != nil && indexOf(ts.data.Messages, ct.MessageID) >= 0
	card := ctCardView(c, p, key, ct, fg, listed, i18n.T("chat.reply.unavailable", "The original message is no longer in this conversation"))
	if listed && card.Clicked() {
		a.ctJump(c, ts, ct)
	}
	return card
}

// ctCardView is the card itself, for Alma's chat and an agent's
// (hdc_cite.go): a button when listed (its Clicked jumps), else a block
// with tip, when there is one, as its tooltip.
func ctCardView(c *ui.Context, p *theme.Palette, key string, ct *msgCite, fg ui.Color, listed bool, tip string) ui.Element {
	var card ui.Element
	if listed {
		card = ui.ButtonBase(c.Key(key)).Label(i18n.T("chat.reply.quote", "Quote") + ": " + ctFlat(ct.Text)).
			Tooltip(i18n.T("chat.reply.jump", "Jump to the original message"))
	} else {
		card = ui.Column(c.Key(key))
		if tip != "" {
			card.Tooltip(tip)
		}
	}
	card.Column().FillWidth().AlignItems(ui.Start).Radius(8.125).Padding(4.875, 8.125).
		Background(ctCardBg(p, listed && card.Hovered())).Transition(colorFade(hoverDuration))
	card.Children(func() {
		ui.RichText(c, ctSpans(ct, fg, p.Dark)...).FontSize(textSm).LineHeight(lhSm).MaxLines(2).
			FillWidth().TextAlign(ui.Start)
	})
	return card
}

// ctComposerBar is the pending cite above the composer's text: the card
// as it will read in the bubble, and a button that drops it.
func (a *App) ctComposerBar(c *ui.Context, p *theme.Palette, key string, rt *n3aReplyTo) {
	s := a.n3aS()
	var ts *threadState
	if key != "" {
		ts = a.states[key]
	}
	ctPendingBar(c, p, func() {
		a.ctCard(c, p, ts, "ct-cite-pending", rt.cite, p.Foreground)
	}, func() { delete(s.pending, key) })
}

// ctPendingBar lays a pending cite's card out beside the button that
// drops it (cancel).
func ctPendingBar(c *ui.Context, p *theme.Palette, card func(), cancel func()) {
	ui.Row(c.Key("ct-cite-bar")).Margin(6.5, 6.5, 0, 6.5).Gap(3.25).AlignItems(ui.Start).Children(func() {
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Children(card)
		label := i18n.T("chat.reply.cancelQuote", "Remove quote")
		btn := ghostIcon{w: 19.5, radius: radiusMd, icon: 11.375, fg: p.MutedForeground, hoverFg: p.Foreground, hoverBg: p.Muted.Alpha(.5)}
		if btn.build(c.Key("ct-cite-cancel"), p, luX, label).Margin(3.25, 0, 0, 0).Clicked() {
			cancel()
		}
	})
}

// ctJump scrolls to the cite's source and marks it: the row pulses and
// the passage lights up in it.
func (a *App) ctJump(c *ui.Context, ts *threadState, ct *msgCite) {
	msgs := a.y2VisibleMsgs(ts, ts.data.Messages)
	if indexOf(msgs, ct.MessageID) < 0 {
		return
	}
	a.n3aJump(c, ts, msgs, ct.MessageID)
	if f := a.n3aS().flash; f != nil {
		f.cite = ct
	}
}

// ctFocusSource moves the keyboard focus to the cited response once its
// jump lands (T3Code #37813): screen readers follow the focus, not the
// scroll. Someone already typing keeps the focus where it is.
func ctFocusSource(c *ui.Context, row ui.Element) {
	if !c.Typing() {
		row.Focusable().FocusRing(false).Focus()
	}
}

// ctKeepFocus keeps a response the focus was moved to able to hold it,
// with no ring: the jump's mark already shows where it is. Until then it
// is no stop of Tab's. FocusWithin, as Focused, would let it go while
// the window is behind another.
func ctKeepFocus(row ui.Element) {
	if row.FocusWithin() {
		row.Focusable().FocusRing(false)
	}
}

// The cite jump's mark: in fast (ease-out), held to be read, out fast.
const (
	ctMarkIn   = 160 * time.Millisecond
	ctMarkHold = 900 * time.Millisecond
	ctMarkOut  = 280 * time.Millisecond
)

// ctMarkLevel is the mark's strength at t into it, 0 to 1; done once it
// is over.
func ctMarkLevel(t time.Duration) (k float32, done bool) {
	switch {
	case t < 0:
		return 0, false
	case t < ctMarkIn:
		return a2PulseEase(float32(t) / float32(ctMarkIn)), false
	case t < ctMarkIn+ctMarkHold:
		return 1, false
	case t < ctMarkIn+ctMarkHold+ctMarkOut:
		return 1 - a2PulseEase(float32(t-ctMarkIn-ctMarkHold)/float32(ctMarkOut)), false
	}
	return 0, true
}

// ctMarkMD lights the cited passage up in message id's markdown while its
// jump's mark plays (unless find in thread holds the highlights).
func (a *App) ctMarkMD(c *ui.Context, p *theme.Palette, o *markdown.Options, id string) func() {
	f := a.n3aS().flash
	if f == nil || f.cite == nil || f.id != id || f.start.IsZero() || o.Highlight != nil {
		return func() {}
	}
	k, done := ctMarkLevel(c.Now().Sub(f.start))
	if done || k <= 0 {
		return func() {}
	}
	bg := ctMarkBg(p, k)
	lines := ctMarkLines(f.cite)
	pre := strings.TrimPrefix(f.cite.Prefix, "…")
	o.Highlight = func(_ *parser.Document, _ int, text string) []markdown.Highlight {
		return ctMarkRanges(text, lines, pre, bg)
	}
	return func() { o.Highlight = nil }
}

// ctMarkBg is the mark's colour at strength k.
func ctMarkBg(p *theme.Palette, k float32) ui.Color {
	if p.Dark {
		return p.Primary.Alpha(.3 * k)
	}
	return p.Primary.Alpha(.22 * k)
}

// ctMarkLines are the passage's lines, as the paragraphs it spans read.
func ctMarkLines(ct *msgCite) []string {
	var out []string
	for _, l := range strings.Split(ct.Text, "\n") {
		if l = strings.TrimSpace(ctFlat(l)); l != "" && l != "…" {
			out = append(out, strings.TrimSuffix(l, "…"))
		}
	}
	return out
}

// ctMarkRanges marks in text (one paragraph) the first of lines found in
// it, preferring the place after pre (the passage's context) when the
// line shows more than once.
func ctMarkRanges(text string, lines []string, pre string, bg ui.Color) []markdown.Highlight {
	flat := []rune(text)
	for _, l := range lines {
		lr := []rune(l)
		at := -1
		for i := 0; i+len(lr) <= len(flat); i++ {
			if string(flat[i:i+len(lr)]) != l {
				continue
			}
			if at < 0 {
				at = i
			}
			if pre != "" && strings.HasSuffix(ctFlat(string(flat[:i])), pre) {
				at = i
				break
			}
		}
		if at >= 0 {
			return []markdown.Highlight{{Start: at, End: at + len(lr), Background: bg}}
		}
	}
	return nil
}
