package app

import (
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// ux25TitlePath is the setting the server adds to the tool model's title
// prompt (generateThreadTitle in electron/server.ts), as T3Code's thread
// title instructions.
const ux25TitlePath = "chat.titleInstructions"

// ux25TitleInstructions is the Tool Model card's "Title instructions": a
// fold, shut unless something is written there, holding a box for how
// threads should be named ("English, under five words").
func (a *App) ux25TitleInstructions(c *ui.Context, p *theme.Palette) {
	s := &a.sw
	T := i18n.T
	v := s.str(ux25TitlePath)
	open := s.titleOpen || v != ""
	ui.Column(c.Key("title-instructions")).Gap(6.5).Margin(13, 0, 0, 0).Children(func() {
		b := ui.ButtonBase(c.Key("toggle")).Gap(4.875).AlignItems(ui.Center).AlignSelf(ui.Start).
			Label(T("settings.toolModel.titleInstructions", "Title instructions"))
		fg := p.MutedForeground
		if b.Hovered() {
			fg = p.Foreground
		}
		fg = fadeColor(b, fgKey{}, fg, hoverDuration)
		b.Children(func() {
			ui.Text(c, T("settings.toolModel.titleInstructions", "Title instructions")).FontSize(textSm).LineHeight(lhSm).TextColor(fg)
			ic := ui.Icon(c, siChevronDown).Size(13, 13).TextColor(fg)
			if !open {
				ic.Rotate(-90)
			}
		})
		if b.Clicked() && v == "" {
			s.titleOpen = !s.titleOpen
			open = s.titleOpen
		}
		if !open {
			return
		}
		ph := T("settings.toolModel.titleInstructionsPlaceholder", "e.g. Always in English, under five words, no emoji")
		if g3Textarea(c.Key("ta"), p, &v, ph, 6).FillWidth().Changed() {
			s.set(ux25TitlePath, v)
		}
	})
}
