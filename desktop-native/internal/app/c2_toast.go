package app

import (
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// c2PushKeyedToast is toast(t, {id}): a live toast with the same id is
// updated in place (its text, kind and timer), not stacked again;
// otherwise a new one is pushed. Callers set the rest on the result.
func (a *App) c2PushKeyedToast(key string, k toastKind, title, desc string) *toastItem {
	for _, it := range a.toasts {
		if it.c2Key == key && it.removed.IsZero() {
			it.kind, it.title, it.desc, it.left = k, title, desc, toastLifetime
			return it
		}
	}
	a.pushToast(k, title, desc)
	it := a.toasts[0]
	it.c2Key = key
	return it
}

// c2ToastTitlePad is .alma-toast-closable [data-title]: the title keeps
// clear of the close button.
func c2ToastTitlePad(it *toastItem) float32 {
	if it.c2Close {
		return 20
	}
	return 0
}

// c2ToastClose is .alma-toast-closable [data-close-button]: inside the
// top-right corner (8/8), 20×20, radius 6, borderless; the glyph at .5
// that shows a --muted surface and full opacity on hover; a 12px X.
func (a *App) c2ToastClose(c *ui.Context, p *theme.Palette, it *toastItem, fg ui.Color, content float32, removed bool) {
	if !it.c2Close {
		return
	}
	b := ui.ButtonBase(c.Key("c2-close")).Absolute().Right(8).Top(8).Size(20, 20).Radius(6).
		Justify(ui.Center).AlignItems(ui.Center).Label("Close toast").Opacity(content)
	op := mpToastCloseHover(b, p, b.Hovered() && !removed) // mp_tips.go: sonner fades it
	b.Children(func() {
		ui.Icon(c, siX).Size(12, 12).TextColor(fg).Opacity(op)
	})
	if b.Clicked() && !removed {
		it.removed = c.Now()
	}
}
