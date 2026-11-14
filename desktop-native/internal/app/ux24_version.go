package app

import (
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/theme"

	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// ux24CopyVersion is the copy button beside About's version (T3Code
// #24788): a bug report wants the exact build, and selecting the text by
// hand was the only way to get it. A check stands in for the icon for a
// moment after it copies.
func (a *App) ux24CopyVersion(c *ui.Context, p *theme.Palette, st *aboutPage) {
	icon, label := luCopy, i18n.T("settings.about.copyVersion", "Copy version")
	if st.verCopied > 0 {
		icon, label = luCheck, i18n.T("common.copied", "Copied")
	}
	if provIconBtn(c.Key("copy-version"), p, icon, 13, label, "", true, false, 24, 24).Clicked() {
		c.WriteClipboard(aboutVersion())
		st.verCopied++
		n := st.verCopied
		time.AfterFunc(ux24CopiedFor, func() {
			a.update(func() {
				if st.verCopied == n {
					st.verCopied = 0
				}
			})
		})
	}
}

const ux24CopiedFor = 1500 * time.Millisecond
