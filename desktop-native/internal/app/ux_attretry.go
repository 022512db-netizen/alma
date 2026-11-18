package app

// ux_attretry: an image whose upload failed stays in the composer and is
// retried where it is (after T3Code #38443 and #38553). The chip used to
// vanish with "Failed to attach … Please try again.", so trying again
// meant finding the file or the screenshot once more. Now the chip stays,
// its picture with a red mark, "Upload failed · Retry" under the name: a
// click uploads it again, its spinner showing meanwhile, and × removes
// it. A message is not sent past it: Send says to retry or remove it
// first, so nothing goes without the picture it was written about.

import (
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// attUploadFailed marks ph failed, with retry to upload it again; a held
// send gives its text back to the box.
func (a *App) attUploadFailed(key string, ph *cmpAtt, name string, parts []d1ImagePart, retry func()) {
	a.showError(i18n.T("chat.uploadFailedToast", "Couldn't upload {{name}}. Click it to retry.", "name", name))
	a.ux24Failed(key)
	if ph == nil || !a.attHas(key, ph) {
		return // removed meanwhile
	}
	if ph.thumb == nil && len(parts) > 0 && parts[0].Thumb != nil {
		ph.thumb = ui.NewBitmap(parts[0].Thumb)
	}
	ph.uploading, ph.failed = false, true
	ph.retry = func() {
		ph.uploading, ph.failed, ph.retry = true, false, nil
		go retry()
	}
}

func (a *App) attHas(key string, at *cmpAtt) bool {
	for _, x := range a.cmp.atts[key] {
		if x == at {
			return true
		}
	}
	return false
}

// attFailedBlocks reports, and says, that key has an image whose upload
// failed, which a send would leave out.
func (a *App) attFailedBlocks(key string) bool {
	for _, at := range a.cmp.atts[key] {
		if at.failed {
			a.showError(i18n.T("chat.uploadFailedBlocks", "An image didn't upload. Retry it or remove it, then send."))
			return true
		}
	}
	return false
}

// attFailedThumb is a failed chip's picture, dimmed under a red mark.
func (a *App) attFailedThumb(c *ui.Context, p *theme.Palette, at *cmpAtt) {
	ui.Box(c).Size(32.5, 32.5).Radius(cmpRadiusLg).Shrink(0).Background(p.Muted).Justify(ui.Center).AlignItems(ui.Center).Children(func() {
		if at.thumb != nil {
			ui.Image(c, at.thumb).Absolute().Left(0).Top(0).Size(32.5, 32.5).Radius(cmpRadiusLg).Opacity(.45)
		}
		ui.Icon(c, a1iRotateCcw).Size(14.625, 14.625).TextColor(p.Destructive)
	})
}
