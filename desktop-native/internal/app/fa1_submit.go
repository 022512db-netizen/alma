package app

import (
	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// fa1ErrorMode is ChatComposer's errorMode (Chat.tsx: !!generationError):
// the conversation's last generation failed and its error still shows.
// The new-chat page has none.
func (a *App) fa1ErrorMode(key string, home bool) bool {
	if home || key == "" {
		return false
	}
	ts := a.states[key]
	return ts != nil && ts.lastError != ""
}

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
