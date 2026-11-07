package app

import "github.com/yetone/alma/desktop-native/internal/i18n"

// The image viewer's annotate mode on a herdr chat's image is
// LightboxWindow's own, as origin keeps it: the hint, the placeholders and
// ⌘↵ are chat.imageAnnotate's, and only the button (gwLbAnnoLabels) and
// the apply label are herdr's; the result goes through annotateForHerdr
// (hdcLbAnnotated) to the chat's composer, as AnnotateDialog's does. The
// dialog itself (e1_annotate.go) opens from the image's hover pill and a
// composer thumbnail.

// fb1LbApplyLabel is the annotate bar's apply button:
// herdr.annotate.add for a herdr chat's image, else chat.imageAnnotate.apply.
func fb1LbApplyLabel(herdrChat bool) string {
	if herdrChat {
		return i18n.T("herdr.annotate.add", "Add to message")
	}
	return i18n.T("chat.imageAnnotate.apply", "Apply edit")
}
