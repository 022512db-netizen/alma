package app

import (
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// mxSnippetDialog draws SelectionReferenceToolbar's SelectionSnippetDialog:
// DialogContent max-w-[440px]; a DialogTitle with the 15px Quote icon; a
// name input (80 characters at most), the selection's first three lines
// and the hint (space-y-3 px-6 py-2); Cancel (ghost) and Create, which
// spins a Loader2 while the snippet is saved; both disabled while busy.
func (a *App) mxSnippetDialog(c *ui.Context, p *theme.Palette, d *msgSnippetDialog, closeFn, create func()) {
	T := i18n.T
	pjDialog(c, p, msgSnipKey, &d.pres, d.open, closeFn, pjDlgOpts{w: 440, top: -1}, func() {
		pjDlgTitleIcon(c, p, pjiQuote, T("references.selectionSnippet.title", "Create text snippet"))
		ui.Column(c).Padding(6.5, 19.5).Gap(9.75).Children(func() {
			ui.Column(c).Gap(9.75).Children(func() { // the inline label's line box sits 22.75 above the input (cz)
				ui.Text(c, T("references.snippetDialog.nameLabel", "Name")).FontSize(textXs).LineHeight(lhXs).
					FontWeight(500).TextColor(p.MutedForeground)
				in := g3Input(c.Key("msg-snip-name"), p, &d.title, T("references.selectionSnippet.namePlaceholder", "Optional, e.g. Read with me")).
					OnSubmit(create)
				// Chromium snaps this fractional-y (369.6) box 1px down and its text ~0.6 DIP down;
				// same outer 29.25, same bottom edge.
				if den, _ := polDensity.Load().(string); den == "" || den == "compact" {
					in.Margin(0.5, 0, 0, 0).Height(swControlH-0.5).Padding(1.25, 9.75, 0, 9.75)
				}
				if r := []rune(d.title); len(r) > 80 { // maxLength=80
					d.title = string(r[:80])
				}
				if d.focus {
					in.Focus()
					d.focus = false
				}
			})
			ui.Text(c, d.text).FontSize(textXs).LineHeight(1.625).TextColor(p.MutedForeground).MaxLines(3)
			ui.Text(c, T("references.selectionSnippet.hint", "")).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground)
		})
		g3DialogFooter(c, func() {
			if g3Button(c.Key("msg-snip-cancel"), p, false, T("common.cancel", "Cancel"), d.busy).Clicked() {
				closeFn()
			}
			if pjPrimaryBtn(c.Key("msg-snip-create"), p, T("references.snippetDialog.create", "Create"), d.busy, d.busy, false).Clicked() {
				create()
			}
		})
	})
}
