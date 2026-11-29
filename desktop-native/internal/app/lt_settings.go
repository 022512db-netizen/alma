package app

import (
	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// ltTargets are the languages live translation writes (electron/live-translate.ts TARGETS).
var ltTargets = []selOpt{
	{"zh-Hans", "简体中文"}, {"zh-Hant", "繁體中文"}, {"ja", "日本語"}, {"ko", "한국어"},
	{"en", "English"}, {"fr", "Français"}, {"de", "Deutsch"}, {"es", "Español"},
}

// chatLiveTranslate is Chat → Live translation: Original (off),
// Translation or Bilingual, for agents' replies in Alma and herdr.
func (a *App) chatLiveTranslate(c *ui.Context, p *theme.Palette) {
	s := &a.sw
	T := i18n.T
	const path = "liveTranslation.mode"
	sGroup(c, p, T("liveTranslate.title", "Live translation"), func() {
		a2Mark(c, p, "settings-chat-live-mode", sRowOf(c.Key("lt-mode"), p, sRowSpec{
			title: T("liveTranslate.mode.title", "Agent replies"),
			reset: s.resetFor(path),
			control: func() {
				cur := s.str(path)
				if cur == "" {
					cur = ltOriginal
				}
				opts := []selOpt{{ltOriginal, ltModeLabel(ltOriginal)}, {ltTranslation, ltModeLabel(ltTranslation)}, {ltBilingual, ltModeLabel(ltBilingual)}}
				if v, ok := sSegmented(c, p, path, cur, opts); ok {
					s.set(path, v)
				}
			}}))
	})
}

// chatLiveTranslateAdvanced is the target language and the model, set once.
func (a *App) chatLiveTranslateAdvanced(c *ui.Context, p *theme.Palette) {
	s := &a.sw
	T := i18n.T
	cur := s.str("liveTranslation.target")
	if cur == "" {
		cur = "zh-Hans"
	}
	a2Mark(c, p, "settings-chat-live-target", sRowOf(c.Key("lt-target"), p, sRowSpec{
		title: T("liveTranslate.target", "Live translation language"), reset: s.resetFor("liveTranslation.target"),
		control: func() {
			if v, ok := s.rowSelect(c, p, "settings-chat-live-target", cur, ltTargets); ok {
				s.set("liveTranslation.target", v)
			}
		}}))
	st := &s.ltPick
	st.path = "liveTranslation.model"
	st.placeholder = T("settings.toolModel.useDefault", "Use Default Tool Model")
	a2Mark(c, p, "settings-chat-live-model", sRowOf(c.Key("lt-model"), p, sRowSpec{
		title: T("liveTranslate.model", "Live translation model"),
		desc:  T("liveTranslate.modelDesc", "A small, fast model is plenty"),
		below: func() { a.modelSelector(c, p, st, false) },
	}))
}
