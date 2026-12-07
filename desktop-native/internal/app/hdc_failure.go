package app

import (
	"context"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// hdcFailureEffect: Antigravity (agy) keeps a refused turn out of its
// transcript, so the chat ends at the message sent while the terminal says
// why (`⚠ This service has been disabled…`). With agy idle and the chat
// ending on your message, read the screen a few times for that warning.
func (a *App) hdcFailureEffect(sel *hdcSel, ps *hdcPaneSt, items []herdr.ChatItem) {
	pane := sel.Pane
	last := ""
	if n := len(items); n > 0 && items[n-1].Kind == herdr.KindUser && !items[n-1].Queued {
		last = items[n-1].ID
	}
	dep := pane.ID + "|" + pane.Agent + "|" + pane.AgentStatus + "|" + last + "|" + strconv.Itoa(ps.sent)
	if e := ps.effects["failure"]; e == nil || e.dep != dep {
		ps.failure = nil
	}
	if pane.Agent != "agy" || pane.AgentStatus == "working" || pane.AgentStatus == "blocked" || last == "" {
		ps.effect("failure", dep, func(context.Context) {})
		return
	}
	b, id := sel.Backend, pane.ID
	ps.effect("failure", dep, func(ctx context.Context) {
		for _, d := range []time.Duration{300, 1500, 4000} {
			if !hdcSleep(ctx, d*time.Millisecond) {
				return
			}
			screen, err := b.Screen(ctx, id, true)
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				continue
			}
			f := herdr.ParseScreenFailure(herdr.PromptStripAnsi(screen))
			if f == nil {
				continue
			}
			a.update(func() {
				if ctx.Err() == nil {
					ps.failure = f
				}
			})
			return
		}
	})
}

// hdcFailureRow is that warning under the message sent: quiet, progressive
// disclosure via uxSplitError — calm single-line headline with expandable
// monospace raw details and one-click Copy.
func (a *App) hdcFailureRow(c *ui.Context, p *theme.Palette, ps *hdcPaneSt, f *herdr.ScreenFailure) {
	if f == nil {
		return
	}
	errKey := f.Message + "\x00" + f.ErrorID
	if ps != nil && ps.errKey != errKey {
		ps.errKey, ps.errOpen = errKey, false
	}
	headline, detail := uxSplitError(f.Message)
	if detail != "" && f.ErrorID != "" {
		detail = detail + "\nError ID: " + f.ErrorID
	}
	ui.Row(c.Key("hdc-failure")).FillWidth().Gap(6.5).AlignItems(ui.Start).Padding(9.75).Radius(8.125).
		Border(1, p.Destructive.Alpha(.2)).Background(p.Destructive.Alpha(.05)).Children(func() {
		ui.Icon(c, a1iCircleAlert).Size(13, 13).Shrink(0).Margin(1.6, 0, 0, 0).TextColor(p.Destructive)
		ui.Column(c).Grow(1).Shrink(1).Gap(3.25).Children(func() {
			ui.Text(c, headline).Selectable().FontSize(textSm).LineHeight(lhSm).
				TextColor(p.MutedForeground).TextAlign(ui.Start)
			if f.ErrorID != "" {
				ui.Text(c, i18n.T("herdr.chat.errorId", "Error ID: {{id}}", "id", f.ErrorID)).Selectable().
					FontSize(textXs).LineHeight(lhXs).Font(theme.FontMono).TextColor(p.MutedForeground.Alpha(.7)).TextAlign(ui.Start)
			}
			if detail != "" && ps != nil {
				ui.Row(c.Key("hdc-err-disc")).Gap(10).Margin(2, 0, 0, 0).AlignItems(ui.Center).Children(func() {
					lbl := i18n.T("chat.errorDetails.show", "Details ▸")
					if ps.errOpen {
						lbl = i18n.T("chat.errorDetails.hide", "Hide details ▾")
					}
					tog := ui.ButtonBase(c.Key("toggle")).Label(lbl)
					tog.Children(func() {
						t := ui.Text(c, lbl).FontSize(textXs).LineHeight(lhXs).FontWeight(500).TextColor(p.MutedForeground)
						if tog.Hovered() {
							t.Underline()
						}
					})
					if tog.Clicked() {
						ps.errOpen = !ps.errOpen
					}
					if ps.errOpen {
						cpLbl := i18n.T("common.copy", "Copy")
						cp := ui.ButtonBase(c.Key("copy")).Label(cpLbl)
						cp.Children(func() {
							t := ui.Text(c, cpLbl).FontSize(textXs).LineHeight(lhXs).FontWeight(500).TextColor(p.MutedForeground)
							if cp.Hovered() {
								t.Underline()
							}
						})
						if cp.Clicked() {
							c.WriteClipboard(detail)
							a.uxCommitHaptic()
							a.showToast(i18n.T("common.copied", "Copied"))
						}
					}
				})
				if ps.errOpen {
					ui.Box(c.Key("hdc-err-raw")).Margin(2, 0, 0, 0).Padding(6, 8).Radius(radiusSm).
						Background(p.Foreground.Alpha(.04)).Border(1, p.Border.Alpha(.6)).Children(func() {
						ui.Text(c, detail).Selectable().Font(theme.FontMono).FontSize(11).LineHeight(1.45).TextColor(p.MutedForeground)
					})
				}
			}
		})
	})
}
