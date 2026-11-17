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

// ux25TitleInstructions is General's "Title instructions" row (under
// Advanced): a box for how threads should be named ("English, under five
// words").
func (a *App) ux25TitleInstructions(c *ui.Context, p *theme.Palette) {
	s := &a.sw
	T := i18n.T
	a2Mark(c, p, "settings-general-title-instructions", sRowOf(c.Key("title-instructions"), p, sRowSpec{
		title: T("settings.toolModel.titleInstructions", "Title instructions"),
		desc:  T("settings.generalShort.titleInstructions", "How the tool model names threads"),
		below: func() {
			v := s.str(ux25TitlePath)
			ph := T("settings.toolModel.titleInstructionsPlaceholder", "e.g. Always in English, under five words, no emoji")
			if g3Textarea(c.Key("ta"), p, &v, ph, 6).FillWidth().Changed() {
				s.set(ux25TitlePath, v)
			}
		},
	}))
}
