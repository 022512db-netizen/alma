package app

import (
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// modelTip is the bubble of a model field: the field beside an effort
// select is narrow and cuts a long name off ("claude-opus-4-5-2025…"), and
// two providers can have a model of the same name. It says the whole name,
// whose it is, and its id where that isn't the name.
func (a *App) modelTip(c *ui.Context, p *theme.Palette, trig ui.Element, key string, m *chModelOpt, open bool) {
	if m == nil || m.value == "" || m.value == agInherit {
		return
	}
	a.mrTooltip(c, p, trig, "model|"+key, mrTop, 420, !open, func() { // mr_tips.go
		ui.Column(c).MinWidth(0).Gap(sgTextY).Children(func() {
			ui.Text(c, m.label).FontSize(textXs).LineHeight(lhXs).FontWeight(500).TextColor(p.PopoverForeground).Wrap()
			if m.providerName != "" {
				ui.Text(c, m.providerName).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).Wrap()
			}
			if m.modelID != "" && m.modelID != m.label {
				ui.Text(c, m.modelID).Font(theme.FontMono).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).Wrap()
			}
		})
	})
}
