package app

import (
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// cvHomeCTA is Main.tsx's hasNoProviders block under the home composer:
// mt-8 flex-col items-center gap-3, a text-xs muted hint and an outline
// sm "Configure Providers" button opening Settings > Providers. Providers
// are refetched whenever the model list changes (a provider was added or
// removed), the stand-in for useProviders' SWR revalidation.
func (a *App) cvHomeCTA(c *ui.Context, p *theme.Palette) {
	cl := a.client
	if cl == nil {
		return
	}
	if !a.cv.provChecked || a.cv.provModels != len(a.models) {
		a.cv.provChecked, a.cv.provModels = true, len(a.models)
		go func() {
			ps, err := cl.Providers(a.ctx)
			if err != nil {
				return
			}
			a.update(func() { a.cv.provNone = len(ps) == 0 })
		}()
	}
	if !a.cv.provNone {
		return
	}
	ui.Column(c).Margin(26, 0, 0, 0).Gap(9.75).AlignItems(ui.Center).Children(func() {
		ui.Text(c, i18n.T("main.configureProvider", "Please configure at least one AI provider to start chatting")).
			FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground)
		if sButton(c, p, btnOutlineSm, i18n.T("providers.configure", "Configure Provider"), false).Clicked() {
			a.showSettings("providers", "")
		}
	})
}
