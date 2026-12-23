package app

import (
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// Several references from one "@" (Discord: Been). A row's box, Shift- or
// ⌘-click and Shift- or ⌘-Enter put the reference in the draft before the
// "@query" being typed and leave the picker open on it; the same again
// takes it out. From then on a click picks too. Enter, Escape or a press
// outside ends it, and the "@query" goes: it was only there to search.

// cmpRefMultiMods says whether a click or an Enter with these modifiers
// adds to what is picked: Shift as in the project filter (ux42), and the
// key a file list uses for it.
func cmpRefMultiMods(m ui.Modifiers) bool { return m&(ui.Shift|ui.Cmd|ui.Ctrl) != 0 }

// cmpRefEnter is Enter on an object: it is picked and the picker closes,
// or, with add held, it is picked and the picker stays. After several,
// Enter on one of them only ends the picking.
func (a *App) cmpRefEnter(key string, c api.CmpRefCandidate, text string, caret int, add bool) (string, int, bool) {
	s := a.cmpRefS()
	if add {
		return a.cmpRefToggle(key, c, text, caret)
	}
	if s.multi {
		if _, _, on := cmpRefPickedAt(text, cmpRuneByte(text, caret), c, s.toks[key]); on {
			t, at := a.cmpRefDone(text, caret)
			return t, at, true
		}
	}
	return a.cmpRefInsert(key, c, text, caret)
}

// cmpRefToggle puts c in the draft before the "@query" at the caret, or
// takes it out, and keeps the picker open on that query.
func (a *App) cmpRefToggle(key string, c api.CmpRefCandidate, text string, caret int) (string, int, bool) {
	s := a.cmpRefS()
	b := cmpRuneByte(text, caret)
	run, _, ok := cmpRefRun(text[:b], true)
	if !ok {
		return a.cmpRefInsert(key, c, text, caret)
	}
	search, typed := s.search, text[run:b]
	next, at := "", 0
	if from, to, on := cmpRefPickedAt(text, b, c, s.toks[key]); on {
		next, at = text[:from]+text[to:], b-(to-from)
	} else {
		t, n, ok := a.cmpRefInsert(key, c, text, caret)
		if !ok {
			return "", 0, false
		}
		i := cmpRuneByte(t, n)
		next, at = t[:i]+typed+t[i:], i+len(typed)
	}
	s.text, s.want, s.multi, s.search = next, true, true, search
	return next, utf8.RuneCountInString(next[:at]), true
}

// cmpRefDone ends picking several: the "@query" left at the caret goes.
func (a *App) cmpRefDone(text string, caret int) (string, int) {
	s := a.cmpRefS()
	b := cmpRuneByte(text, caret)
	if run, _, ok := cmpRefRun(text[:b], true); ok {
		text, b = text[:run]+text[b:], run
	}
	s.text, s.want, s.multi, s.search = text, false, false, ""
	return text, utf8.RuneCountInString(text[:b])
}

// cmpRefPickedAt finds c in the draft, with the space after it. The
// "@query" at the caret (b) is not a reference, whatever it spells.
func cmpRefPickedAt(text string, b int, c api.CmpRefCandidate, toks []cmpRefToken) (from, to int, ok bool) {
	run := -1
	if r, _, open := cmpRefRun(text[:b], true); open {
		run = r
	}
	end := func(i int) int {
		if i < len(text) && text[i] == ' ' {
			return i + 1
		}
		return i
	}
	if c.Kind == cmpRefBotKind {
		tag := "@" + c.ID
		for i := 0; ; {
			n := strings.Index(text[i:], tag)
			if n < 0 {
				return 0, 0, false
			}
			i += n
			if e := i + len(tag); i != run && (e == len(text) || strings.IndexByte(" \t\n", text[e]) >= 0) {
				return i, end(e), true
			}
			i += len(tag)
		}
	}
	for _, g := range cmpRefSegments(text, toks, nil) {
		if g.tok.uri == c.URI && g.start != run {
			return g.start, end(g.end), true
		}
	}
	return 0, 0, false
}

// cmpRefMarkPicked is which rows the draft refers to, as of this frame.
func (a *App) cmpRefMarkPicked(s *cmpRefState, key, text string) {
	if s.picked == nil {
		s.picked = map[string]bool{}
	}
	clear(s.picked)
	b := cmpRuneByte(text, s.caret)
	run := -1
	if r, _, ok := cmpRefRun(text[:b], true); ok {
		run = r
	}
	for _, g := range cmpRefSegments(text, s.toks[key], nil) {
		if g.start != run {
			s.picked[g.tok.uri] = true
		}
	}
	for _, c := range s.bots {
		if _, _, on := cmpRefPickedAt(text, b, c, nil); on {
			s.picked[c.URI] = true
		}
	}
}

// cmpRefCheck is a row's icon, which gives way to its box on the row under
// the pointer, on a picked one, and on every row while several are being
// picked (show). It reports whether the box was clicked.
func cmpRefCheck(c *ui.Context, p *theme.Palette, cd api.CmpRefCandidate, on, show bool) bool {
	if !on && !show {
		ui.Icon(c, cmpRefIcon(cd.Kind)).Size(14, 14).TextColor(p.MutedForeground).Shrink(0)
		return false
	}
	label := i18n.T("references.picker.add", "Add {{name}} and keep picking", "name", cd.Title)
	if on {
		label = i18n.T("references.picker.drop", "Take {{name}} out", "name", cd.Title)
	}
	// 21 px to hit, in the icon's 14.
	b := ui.ButtonBase(c.Key("ref-chk-"+cd.URI)).Size(21, 21).Margin(-3.5).Radius(radiusSm).
		Justify(ui.Center).AlignItems(ui.Center).Shrink(0).Role(ui.RoleCheckBox).Checked(on).Label(label).Tooltip(label)
	hov := b.Hovered()
	b.Children(func() {
		box := ui.Box(c).Size(13, 13).Radius(3.25).Justify(ui.Center).AlignItems(ui.Center)
		if on {
			box.Background(p.Primary).Children(func() {
				ui.Icon(c, luCheck).Size(10, 10).TextColor(p.PrimaryForeground)
			})
			return
		}
		fg := p.MutedForeground.Alpha(0.6)
		if hov {
			fg = p.Foreground
		}
		box.Border(1, fg)
	})
	return b.Clicked()
}
