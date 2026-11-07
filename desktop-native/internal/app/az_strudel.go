package app

// StrudelBlock's code body (strudel-block.tsx): `relative overflow-auto
// max-h-64 p-3 bg-background/50` around a `relative` wrapper holding the
// shiki-highlighted code (`block whitespace-pre-wrap break-all text-sm
// font-mono`, one-light / one-dark-pro) and the active-location overlays,
// positioned against that wrapper so they scroll with the code. A code
// change scrolls the container to its end (the auto-scroll effect).

import (
	"math"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/egoist/mygo/ui/editor"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// azStrudelFont is text-sm font-mono.
var azStrudelFont = ui.Font{Family: theme.FontMono, Size: textSm, LineHeight: lhSm}

// azStrudelView is a block's scroll place and highlighted text, by the
// hash of its code: a new code is a new view, which starts at its end.
type azStrudelView struct {
	scroll ui.ScrollState
	text   string // the code as drawn: tabs expanded
	dark   bool
	x2gen  int // x2_codetheme.go
	spans  []ui.Span
	// the highlight boxes' layout
	hlW    float32
	hlKey  string
	hlRect []ui.Rect
}

var azStrudelViews = map[string]*azStrudelView{}

func azStrudelViewOf(key, code string, dark bool) *azStrudelView {
	v := azStrudelViews[key]
	if v == nil {
		if len(azStrudelViews) > 256 {
			clear(azStrudelViews)
		}
		v = &azStrudelView{}
		v.scroll.Y = math.MaxFloat32 // auto-scroll: a new code shows its end
		v.dark = !dark
		azStrudelViews[key] = v
	}
	if v.spans == nil || v.dark != dark || v.x2gen != x2CodeGen(dark) {
		v.dark = dark
		v.x2gen = x2CodeGen(dark)
		colors := x2CodePal(dark) // x2_codetheme.go: the base46 scheme's colours
		var sb strings.Builder
		v.spans = v.spans[:0]
		for i, line := range artTokenize(editor.LanguageFor("strudel.js"), code) {
			if i > 0 {
				v.spans = append(v.spans, ui.Span{Text: "\n", Color: colors[artRText]})
				sb.WriteByte('\n')
			}
			for _, r := range line {
				v.spans = append(v.spans, ui.Span{Text: r.text, Color: colors[r.role], Italic: r.role == artRComment})
				sb.WriteString(r.text)
			}
		}
		v.text = sb.String()
		if v.text == "" {
			v.spans = []ui.Span{{Text: " "}}
		}
	}
	return v
}

// azStrudelCode is the code body. hl draws the playing block's active
// locations (s.mini filtered by s.activeKey).
func (a *App) azStrudelCode(c *ui.Context, p *theme.Palette, key, code string, dark, hl bool) {
	v := azStrudelViewOf(key, code, dark)
	ui.Scroll(c.Key(polStrudelKey{key, 4})).FillWidth().MaxHeight(208).Background(p.Background.Alpha(0.5)).
		Padding(9.75).TrackScroll(&v.scroll).Children(func() {
		body := ui.Column(c.Key(polStrudelKey{key, 2})).AlignSelf(ui.Stretch)
		if hl {
			accent := p.Accent
			body.DrawOver(func(pt *ui.Painter, r ui.Rect) {
				for _, q := range a.azStrudelRects(v, r) {
					pt.Fill(q, accent.Alpha(0.2), 2)
					pt.Stroke(q, accent, 2, 1)
				}
			})
		}
		body.Children(func() {
			ui.RichText(c, v.spans...).Font(azStrudelFont.Family).FontSize(textSm).LineHeight(lhSm).
				TextColor(p.Foreground).Selectable()
		})
	})
}

// azStrudelRects are the active locations' boxes in the code element r:
// a box per visual line, merged along it, at least 4 wide, as the
// overlays are.
func (a *App) azStrudelRects(v *azStrudelView, r ui.Rect) []ui.Rect {
	s := &a.pol().strudel
	if v.hlW != r.W || v.hlKey != s.activeKey {
		v.hlW, v.hlKey = r.W, s.activeKey
		v.hlRect = v.hlRect[:0]
		lay := ui.ShapeText(v.text, azStrudelFont, r.W)
		active := map[string]bool{}
		for _, id := range strings.Split(s.activeKey, ",") {
			active[id] = true
		}
		for _, m := range s.mini {
			if !active[strconv.Itoa(m[0])+":"+strconv.Itoa(m[1])] || m[1] <= m[0] || m[1] > len(v.text) {
				continue
			}
			var line []ui.Rect
			for _, q := range lay.SelectionRects(ui.TextInputRange{Start: m[0], End: m[1]}) {
				if q.W == 0 || q.H == 0 {
					continue
				}
				if n := len(line); n > 0 && azAbs32(line[n-1].Y-q.Y) < 1 {
					l := &line[n-1]
					x1 := max(l.X+l.W, q.X+q.W)
					l.X = min(l.X, q.X)
					l.W = x1 - l.X
					l.H = max(l.H, q.H)
					continue
				}
				line = append(line, q)
			}
			for _, q := range line {
				q.W = max(q.W, 4)
				v.hlRect = append(v.hlRect, q)
			}
		}
	}
	out := make([]ui.Rect, len(v.hlRect))
	for i, q := range v.hlRect {
		out[i] = ui.Rect{X: r.X + q.X, Y: r.Y + q.Y, W: q.W, H: q.H}
	}
	return out
}

// azStrudelStopWindow stops the Live Coding window's engine when an
// inline block starts playing, so that one engine plays at a time.
func (a *App) azStrudelStopWindow() {
	if a.gwlS().playing {
		a.gwlStop()
	}
}
