package app

import (
	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// fa1ErrorSubmit is PromptInputSubmit's status 'error': !bg-destructive/10
// (hover /20) over the disabled mute disc too, the X text-destructive, or
// text-muted-foreground/60 when disabled (the later class wins).
func fa1ErrorSubmit(p *theme.Palette, disabled, hovered bool) (bg, fg ui.Color) {
	bg, fg = p.Destructive.Alpha(0.1), p.Destructive
	if hovered {
		bg = p.Destructive.Alpha(0.2)
	}
	if disabled {
		fg = p.MutedForeground.Alpha(0.6)
	}
	return bg, fg
}
