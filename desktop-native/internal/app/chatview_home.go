package app

import (
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// cvHomeCTA is Main.tsx's hasNoProviders block under the home composer,
// native's one-step setup card (fr_quicksetup.go). Providers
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
	a.frQuickSetup(c, p) // fr_quicksetup.go: connect a model in one step
}
