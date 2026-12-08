package app

import (
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// fb1: inline code, rules and bullets as each origin surface's CSS has
// them (index.css .support-md / .alma-prose, Streamdown 1.6.10 defaults,
// the user bubble's ReactMarkdown components).

// fb1ProseRule is .alma-prose hr's margin-block, 1.25rem, in ems of the
// chat's 13px text.
const fb1ProseRule = 1.25

// fb1CodePill gives th's code spans an inline box: size DIPs of text over
// bg in fg, padX/padY DIPs of padding and corners of radius DIPs, as
// `rounded bg-muted px-1.5 py-0.5 font-mono text-sm` lays one out.
func fb1CodePill(th *markdown.Theme, bg, fg ui.Color, size, padX, padY, radius float32) {
	if th.FontSize <= 0 || size <= 0 {
		return
	}
	th.Code, th.CodeBackground = fg, bg
	th.CodeSize = size / th.FontSize
	th.CodePadding = [2]float32{padX / size, padY / size}
	th.CodeRadius = radius
}

// fb1StreamdownMd is Streamdown's own look where it renders without
// .alma-prose (project consult, mentions, file preview): the inline-code
// pill and `my-6` (1.5rem) rules.
func fb1StreamdownMd(th *markdown.Theme, p *theme.Palette) {
	if th == nil || th.FontSize <= 0 {
		return
	}
	fb1CodePill(th, p.Muted, th.Code, textSm, 4.875, 1.625, 3.25)
	th.RuleSpacing = 19.5 / th.FontSize
}

// fb1CodeWash is inline code's fill in a reply and in your own bubble:
// the surface's ink at 7% (10% in dark), as on iOS and Android, so a code span
// reads as code on the page and on the bubble alike. Muted was the
// bubble's own colour and a 4.5% wash vanished on white, so code showed
// as bare mono words (Discord: humorce).
func fb1CodeWash(ink ui.Color) ui.Color {
	if int(ink.R)+int(ink.G)+int(ink.B) > 3*128 { // light ink: a dark surface
		return ink.Alpha(.1)
	}
	return ink.Alpha(.07)
}

// fb1InlineCode is inline code's fill and ink in a reply: the theme's
// own inline_code_bg / inline_code_fg when it sets them, else the code
// wash and ink (Discord: Shovelry).
func fb1InlineCode(p *theme.Palette, ink ui.Color) (bg, fg ui.Color) {
	bg, fg = fb1CodeWash(p.Foreground), ink
	if p.InlineCodeBg != (ui.Color{}) {
		bg = p.InlineCodeBg
	}
	if p.InlineCodeFg != (ui.Color{}) {
		fg = p.InlineCodeFg
	}
	return bg, fg
}

// fb1UserMd is the user bubble's code component (`rounded bg-muted
// text-foreground px-1.5 py-0.5 font-mono text-sm`); its rules have
// preflight's margin 0, the paragraphs' mt-2 around them as BlockSpacing.
func fb1UserMd(th *markdown.Theme, fg ui.Color) {
	fb1CodePill(th, fb1CodeWash(fg), fg, textSm, 4.875, 1.625, 3.25)
	th.RuleSpacing = 0
}

// fb1SupportMd is .support-md: code padding 0.1em 0.35em with 4px
// corners, hr margin 0.6em 0, and disc bullets at every depth.
func fb1SupportMd(th *markdown.Theme) {
	th.CodePadding = [2]float32{0.35, 0.1}
	th.CodeRadius = 4
	th.RuleSpacing = 0.6
	th.DiscBullets = true
}
