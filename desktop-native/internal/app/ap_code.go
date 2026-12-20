package app

// CodeRenderer: the artifact's source, shiki-colored (one-light /
// one-dark-pro, through the Files tab's tokenizer), with a sticky gutter,
// a pulsing cursor while it streams and a follow-the-tail scroll. Rows are
// built only where the viewport shows them.

import (
	"math"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

const (
	apCodeRow      = artCodeSize * 1.5 // leading-[1.5]
	apCodeThrottle = 300 * time.Millisecond
)

// apCodeCache is the highlighted lines of one content and scheme, and the
// scroll state.
type apCodeCache struct {
	content string
	dark    bool
	lang    string
	lines   [][]ui.Span
	cols    []int
	codeW   float32
	at      time.Time

	scroll     ui.ScrollState
	userScroll bool
	prevLen    int

	x2gen int // x2_codetheme.go
}

// apDisplayLang is getDisplayLanguage.
func apDisplayLang(art *apArtifact) string {
	if art.lang != "" {
		return art.lang
	}
	return map[string]string{"code": "text", "html": "html", "react": "tsx", "mermaid": "text", "svg": "xml", "script": "typescript"}[art.typ]
}

func (cc *apCodeCache) build(p *theme.Palette, lang, content string) {
	pal := x2CodePal(p.Dark) // x2_codetheme.go: the base46 scheme's colours
	cc.x2gen = x2CodeGen(p.Dark)
	toks := artTokenize(editor.LanguageNamed(lang), content)
	cc.lines = make([][]ui.Span, len(toks))
	cc.cols = make([]int, len(toks))
	maxCols := 0
	for i, runs := range toks {
		n := 0
		spans := make([]ui.Span, 0, len(runs))
		for _, r := range runs {
			n += utf8.RuneCountInString(r.text)
			spans = append(spans, ui.Span{Text: r.text, Color: pal[r.role], Italic: r.role == artRComment})
		}
		cc.lines[i], cc.cols[i] = spans, n
		maxCols = max(maxCols, n)
	}
	cc.codeW = float32(maxCols) * artMonoAdvance()
	cc.content, cc.dark, cc.lang = content, p.Dark, lang
}

func (a *App) apCodeRenderer(c *ui.Context, p *theme.Palette, s *apState, art *apArtifact) {
	cc := s.code[art.id]
	if cc == nil {
		cc = &apCodeCache{}
		s.code[art.id] = cc
	}
	lang := apDisplayLang(art)
	now := c.Now()
	if cc.content != art.content || cc.dark != p.Dark || cc.lang != lang || cc.x2gen != x2CodeGen(p.Dark) {
		// Streaming re-highlights at most every 300ms.
		if !art.streaming || cc.lines == nil || now.Sub(cc.at) >= apCodeThrottle || cc.dark != p.Dark || cc.x2gen != x2CodeGen(p.Dark) {
			cc.build(p, lang, art.content)
			cc.at = now
		} else {
			c.After(apCodeThrottle - now.Sub(cc.at))
		}
	}
	if art.content == "" {
		return
	}
	lines := cc.lines
	n := len(lines)
	bg := fa3CodeBg(p) // fa3_codebg.go: the theme's muted/background mix
	numFg := p.MutedForeground.Alpha(0.4)
	adv := artMonoAdvance()
	digits := len(strconv.Itoa(n))
	gutter := max(float32(artCodeGutter), 9.75+13+float32(digits)*adv)
	padY := float32(0)
	if art.plain {
		gutter, padY = 6.5, 6.5
	}

	// Follow the tail while streaming, unless scrolled up.
	if art.streaming && !cc.userScroll && len(art.content) > cc.prevLen {
		cc.scroll.Y = math.MaxFloat32
	}
	cc.prevLen = len(art.content)

	sc := ui.ScrollBoth(c.Key("ap-code")).Grow(1).FillWidth().MinHeight(0).TrackScroll(&cc.scroll)
	if !art.plain {
		sc.Background(bg) // plain: only the block is tinted
	}
	if cc.scroll.Y <= cc.scroll.MaxY {
		cc.userScroll = cc.scroll.MaxY-cc.scroll.Y >= 20
	}
	vp := sc.Bounds()
	viewH := vp.H
	if viewH <= 0 {
		viewH = 900
	}
	contentW := gutter + cc.codeW + 13 + 13
	if art.plain {
		contentW = gutter*2 + cc.codeW
	}
	y := max(0, min(cc.scroll.Y, max(cc.scroll.MaxY, float32(n)*apCodeRow))-padY)
	first := max(0, int(y/apCodeRow)-4)
	last := min(n, int((y+viewH)/apCodeRow)+5)
	sc.Children(func() {
		body := ui.Box(c.Key("ap-code-body")).Width(max(contentW, vp.W)).Height(float32(n)*apCodeRow + padY*2)
		if art.plain {
			body.Background(bg)
		}
		body.Children(func() {
			if art.plain {
				fa3ZipPre(c, p.Dark, vp.W, float32(n)*apCodeRow+padY*2) // fa3_codebg.go: Shiki's <pre>, as wide as the view
			}
			for i := first; i < last; i++ {
				lc := c.Key(i)
				top := float32(i)*apCodeRow + padY
				ui.RichText(lc, lines[i]...).Font(theme.FontMono).FontSize(artCodeSize).LineHeight(1.5).
					NoWrap().Absolute().Top(top).Left(gutter).Selectable()
				if art.streaming && i == n-1 {
					cur := ui.Box(lc.Key("cur")).Absolute().Top(top+(apCodeRow-13)/2).Left(gutter+float32(cc.cols[i])*adv+1.625).
						Size(6.5, 13).Radius(radiusSm).Background(p.Primary)
					// animate-pulse: opacity 1 → .5 → 1.
					cosPaintPulse(cur)
				}
				if art.plain {
					continue
				}
				ui.Text(lc, strconv.Itoa(i+1)).Font(theme.FontMono).FontSize(artCodeSize).LineHeight(1.5).
					TextColor(numFg).TextAlign(ui.End).Absolute().Top(top).Left(cc.scroll.X).
					Width(gutter).Height(apCodeRow).Padding(0, 13, 0, 9.75).Background(bg).Unselectable()
			}
		})
	})
}

// cosPaintPulse is animate-pulse as a cosine, Opacity(0.75 +
// 0.25·cos(2πt)) over a 2s Loop, read as e paints (PaintLoop,
// PaintAlpha): e then fades again alone, without building the view. For a
// lone element.
func cosPaintPulse(e ui.Element) ui.Element {
	t := e.PaintLoop("pulse", 2*time.Second, ui.Linear)
	return e.PaintAlpha(func(p *ui.Painter) float32 {
		return float32(0.75 + 0.25*math.Cos(2*math.Pi*float64(t(p))))
	})
}
