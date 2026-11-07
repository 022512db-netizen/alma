package app

import (
	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// gwAnnoT picks the herdr wording (AnnotateDialog, herdr.annotate.*) when
// the image being marked is a herdr chat's, else the thread's.
func gwAnnoT(an *gwAnno, herdrKey, herdrFallback, key, fallback string) string {
	if an != nil && an.herdr {
		return i18n.T(herdrKey, herdrFallback)
	}
	return i18n.T(key, fallback)
}

// gwLbAnnoLabels is the lightbox's annotate button: label and title.
func gwLbAnnoLabels(herdrChat bool) (label, title string) {
	if herdrChat {
		return i18n.T("herdr.annotate.action", "Annotate"), i18n.T("herdr.annotate.title", "Annotate image")
	}
	return i18n.T("chat.imageAnnotate.button", "Annotate & Edit"), i18n.T("chat.imageAnnotate.buttonTitle", "Mark up the image and let AI edit it")
}

// gwLbEmpty is LightboxWindow with no images yet: the header's counter
// reads "-" and the stage shows the loading ring.
func gwLbEmpty(c *ui.Context, root ui.Element) {
	white := ui.RGB(255, 255, 255)
	root.Children(func() {
		ui.Row(c.Key("gw-lb-head")).Padding(9.75, 13).Background(ui.RGBA(0, 0, 0, 0.5)).AlignItems(ui.Center).Shrink(0).FillWidth().DragWindow().Children(func() {
			ui.Text(c, "-").FontSize(textSm).LineHeight(lhSm).TextColor(white.Alpha(0.7))
		})
		ui.Box(c.Key("gw-lb-empty")).Grow(1).FillWidth().MinHeight(0).Justify(ui.Center).AlignItems(ui.Center).Children(func() {
			gwBorderSpinner(c, 32.5, white)
		})
	})
}
