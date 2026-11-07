package app

import (
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// fa5ModelPlaceholder is the model combobox's placeholder: QuickChat.tsx
// passes i18n.t('quickChat.selectModel'); the main composer keeps the
// combobox's untranslated default ("Select model...").
func (a *App) fa5ModelPlaceholder(def string) string {
	if a.qw.quick {
		return i18n.T("quickChat.selectModel", def)
	}
	return def
}

// fa5QcSubmitStatus is QuickChat's PromptInputSubmit status
// (generationError ? 'error' : …); the main window keeps its own.
func (a *App) fa5QcSubmitStatus(status string) string {
	if !a.qw.quick || status != "ready" || a.current == "" {
		return status
	}
	if ts := a.state(a.current); ts != nil && ts.lastError != "" {
		return "error"
	}
	return status
}

// fa5SubmitErrColors is PromptInputSubmit's isError look:
// !bg-destructive/10 hover:!bg-destructive/20 (over disabled:bg-muted too),
// text-destructive unless disabled (text-muted-foreground/60 wins then).
func fa5SubmitErrColors(p *theme.Palette, hovered, disabled bool) (bg, fg ui.Color) {
	bg, fg = p.Destructive.Alpha(0.1), p.Destructive
	if hovered {
		bg = p.Destructive.Alpha(0.2)
	}
	if disabled {
		fg = p.MutedForeground.Alpha(0.6)
	}
	return bg, fg
}

// fa5QcErrorBanner is QuickChat.tsx's generation error card at the top of
// the input area: px-2 pt-2, then px-3 py-2 gap-2, a 13px title, 11px text
// (arbitrary px sizes, which the UI density does not scale)
// and a p-1 round close button.
func (a *App) fa5QcErrorBanner(c *ui.Context, p *theme.Palette) {
	if a.current == "" {
		return
	}
	ts := a.state(a.current)
	if ts == nil || ts.lastError == "" {
		return
	}
	const lh = 4.0 / 3 // text-xs's line-height, which the arbitrary sizes inherit
	ui.Column(c.Key("fa5-qc-error")).Shrink(0).Padding(6.5, 6.5, 0, 6.5).Children(func() {
		ui.Row(c).Padding(6.5, 9.75).Gap(6.5).Radius(8.125).AlignItems(ui.Start).
			Background(p.Destructive.Alpha(0.1)).Border(1, p.Destructive.Alpha(0.4)).Children(func() {
			ui.Icon(c, a1iTriangleAlert).Size(11.375, 11.375).Shrink(0).Margin(1.625, 0, 0, 0).TextColor(p.Destructive)
			ui.Column(c).Grow(1).Shrink(1).Children(func() {
				ui.Text(c, i18n.T("errors.generationError", "Generation error")).FontSize(13).LineHeight(lh).
					FontWeight(500).TextColor(p.Destructive).Wrap()
				ui.Text(c, ts.lastError).Selectable().FontSize(11).LineHeight(lh).TextColor(p.Destructive.Alpha(.9)).Wrap()
			})
			x := ui.ButtonBase(c.Key("close")).Size(16.25, 16.25).Radius(999).Shrink(0).Justify(ui.Center).AlignItems(ui.Center).
				Label(i18n.T("common.close", "Close"))
			if x.Hovered() {
				x.Background(p.Destructive.Alpha(.1))
			}
			x.Transition(colorFade(150 * time.Millisecond))
			x.Children(func() { ui.Icon(c, luX).Size(9.75, 9.75).TextColor(p.Destructive) })
			if x.Clicked() {
				ts.lastError = ""
			}
		})
	})
}
