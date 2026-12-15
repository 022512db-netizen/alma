package app

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// The support dialog's replies are react-markdown's bare elements under
// .support-md (index.css "零权限客服气泡内的 Markdown"), not the chat's
// renderer: no highlighting, no language bar, no copy button.
//
//	p, ul, ol      margin .35em 0      li  margin .15em 0
//	ul, ol         padding-left 1.25em
//	h1–h4          1em, 600, margin .5em 0 .25em (h5/h6: preflight's
//	               inherited size and weight, no margin)
//	code           .85em, currentColor 10%, radius 4
//	pre            currentColor 8%, radius 8, padding .6em .8em
//
// currentColor is the bubble's text-foreground/90, so the tints are
// 9% and 7.2% of the foreground (hr: 13.5%). Blockquotes are preflight's:
// no bar, no indent, list markers in the text colour.

// fa2Zero is a spacing of none: mygo's Theme reads 0 as "the default".
const fa2Zero = 0.0001

// fa2SupMarkdown sets st.md's theme and code blocks for p.
func fa2SupMarkdown(p *theme.Palette, md *markdown.Options, codeFont string) {
	if codeFont == "" {
		codeFont = theme.FontMono
	}
	fg := p.Foreground.Alpha(0.9)
	th := &markdown.Theme{
		FontSize:       textSm,
		CodeFont:       codeFont,
		LineHeight:     1.625,
		CodeLineHeight: 1.625,
		Text:           fg,
		Muted:          fg, // markers and quotes are plain text there
		QuoteText:      fg,
		QuoteBar:       ui.RGBA(1, 1, 1, 0), // none (zero would be the default)
		QuoteBarWidth:  fa2Zero,
		QuotePadding:   fa2Zero,
		Rule:           p.Foreground.Alpha(0.135),
		Link:           fg, // Tailwind preflight: a { color: inherit }
		Strong:         fg,
		StrongWeight:   600,
		Code:           fg,
		CodeBackground: p.Foreground.Alpha(0.09),
		CodeSize:       0.85,
		BlockSpacing:   0.35,
		ItemSpacing:    0.15,
		ListIndent:     1.25,
	}
	for i := range th.Headings {
		th.Headings[i] = markdown.HeadingStyle{Size: 1, Weight: 600, Color: fg, Top: 0.5, Bottom: 0.25}
		if i >= 4 {
			th.Headings[i] = markdown.HeadingStyle{Size: 1, Weight: 400, Color: fg, Top: fa2Zero, Bottom: fa2Zero}
		}
	}
	fb1SupportMd(th) // fb1_markdown.go
	md.Theme = th
	pre := p.Foreground.Alpha(0.072)
	md.CodeBlock = func(c *ui.Context, b *markdown.CodeBlockView) {
		code := strings.TrimSuffix(b.Code(), "\n")
		ui.Column(c).AlignSelf(ui.Stretch).Background(pre).Radius(8).Clip().Children(func() {
			ui.ScrollHorizontal(c).AlignSelf(ui.Stretch).Children(func() {
				ui.Text(c, code).Font(codeFont).FontSize(textSm*0.85).LineHeight(1.625).TextColor(fg).
					NoWrap().Selectable().Shrink(0).Padding(0.6*textSm, 0.8*textSm)
			})
		})
	}
}
