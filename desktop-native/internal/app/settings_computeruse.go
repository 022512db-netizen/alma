package app

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// ComputerUseSettings.tsx: the helper's status and permissions, a setup
// test, the three computerUse* toggles, and the approved-apps list with
// its revoke confirmation.

func init() { settingsPages["computer-use"] = (*App).settingsComputerUse }

type cuState struct {
	asked      bool
	helper     *api.CUStatus
	perms      *api.CUPermissions
	ping       *api.CUPing
	approvals  []api.CUApproval
	pingGen    int
	granting   bool
	testBusy   bool
	testResult string

	revoke   g4Dlg
	revokeID string
}

// cuLoad is the SWR fetches: the status (and, once the helper is there,
// its permissions and ping) and the approvals.
func (a *App) cuLoad(st *cuState, helper, approvals bool) {
	if a.client == nil {
		return
	}
	client, ctx := a.client, a.ctx
	if helper {
		go func() {
			h, err := client.CUStatus(ctx)
			if err != nil {
				return
			}
			a.update(func() {
				st.helper = h
				if h.Available {
					a.cuLoadPerms(st)
					a.cuLoadPing(st)
				}
			})
		}()
	}
	if approvals {
		go func() {
			list, err := client.CUApprovals(ctx)
			if err != nil {
				return
			}
			a.update(func() { st.approvals = list })
		}()
	}
}

func (a *App) cuLoadPerms(st *cuState) {
	client, ctx := a.client, a.ctx
	go func() {
		pm, err := client.CUPermissions(ctx)
		if err != nil {
			return
		}
		a.update(func() { st.perms = pm })
	}()
}

// cuLoadPing fetches the ping and, as refreshInterval: 15_000 does, again
// every 15s while the Settings window is open.
func (a *App) cuLoadPing(st *cuState) {
	st.pingGen++
	gen := st.pingGen
	client, ctx := a.client, a.ctx
	go func() {
		pg, err := client.CUPing(ctx)
		a.update(func() {
			if err == nil {
				st.ping = pg
			}
			if gen != st.pingGen {
				return
			}
			time.AfterFunc(15*time.Second, func() {
				a.update(func() {
					if gen == st.pingGen && a.sw.pages != nil && pageState[cuState](&a.sw, "computer-use") == st && st.helper != nil && st.helper.Available {
						a.cuLoadPing(st)
					}
				})
			})
		})
	}()
}

func cuRelative(iso *string) string {
	if iso == nil || *iso == "" {
		return g4T("settings.computerUse.never", "never")
	}
	t, err := time.Parse(time.RFC3339Nano, *iso)
	if err != nil {
		return g4T("settings.computerUse.never", "never")
	}
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return g4T("settings.computerUse.justNow", "just now")
	case d < time.Hour:
		return g4T("settings.computerUse.minutesAgo", "{{n}}m ago", "n", int(math.Round(d.Minutes())))
	case d < 24*time.Hour:
		return g4T("settings.computerUse.hoursAgo", "{{n}}h ago", "n", int(math.Round(d.Hours())))
	}
	return g4T("settings.computerUse.daysAgo", "{{n}}d ago", "n", int(math.Round(d.Hours()/24)))
}

// cuBox is the rounded-md border-border/60 bg-muted/N px-3 py-2 panel.
func cuBox(c *ui.Context, p *theme.Palette, wash float32) ui.Element {
	return ui.Row(c).Padding(sgTilePad, sgNotePad).Radius(sgNestRadius).Border(sgRule, p.Border.Alpha(0.6)).Background(p.Muted.Alpha(wash))
}

// cuStatusIcon is CheckCircle2 text-green-500 or XCircle text-destructive.
func cuStatusIcon(c *ui.Context, p *theme.Palette, ok bool) ui.Element {
	if ok {
		return ui.Icon(c, siCircleCheck).Size(13, 13).TextColor(g4Green).Shrink(0)
	}
	return ui.Icon(c, siCircleX).Size(13, 13).TextColor(p.Destructive).Shrink(0)
}

// cuCaption is the text-xs font-medium uppercase section caption.
func cuCaption(c *ui.Context, p *theme.Palette, s string) ui.Element {
	return g4Text(c, strings.ToUpper(s), textXs, 13, 500, p.MutedForeground)
}

func (a *App) settingsComputerUse(c *ui.Context, p *theme.Palette) {
	s := &a.sw
	st := pageState[cuState](s, "computer-use")
	if !st.asked {
		st.asked = true
		a.cuLoad(st, true, true)
	}
	available := st.helper != nil && st.helper.Available

	sgStack(c, func() {
		sCard(c, p, func() {
			ui.Column(c).Gap(sgTextY).Children(func() {
				ui.Row(c).Gap(sgIconX).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, siCUCpu).Size(13, 13).TextColor(p.MutedForeground)
					g4Text(c, g4T("settings.computerUse.title", "Computer Use"), 13, dnLH(13), 500, p.Foreground)
				})
				g4Rich(c, textSm, 16.25, p.MutedForeground,
					g4T("settings.computerUse.desc1", ""), "`Alma Computer Use.app`", g4T("settings.computerUse.desc2", ""))
			})

			// Helper status
			ui.Column(c).Gap(sgFieldY).Children(func() {
				cuCaption(c, p, g4T("settings.computerUse.helperSection", "Helper"))
				cuBox(c, p, 0.3).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(sgInlineX).Children(func() {
					ui.Row(c).Gap(sgIconX).AlignItems(ui.Center).Shrink(1).MinWidth(0).Children(func() {
						cuStatusIcon(c, p, available)
						path := g4T("settings.computerUse.helperPathMissing", "(not found — run `pnpm build:computer-use`)")
						if st.helper != nil && st.helper.HelperPath != nil {
							path = *st.helper.HelperPath
						}
						g4Xs(c, path, p.Foreground).Font(theme.FontMono)
					})
					if st.ping != nil {
						g4Xs(c, "v"+st.ping.Version, p.MutedForeground).Shrink(0)
					}
				})
			})

			// Permissions
			ui.Column(c).Gap(sgFieldY).Children(func() {
				cuCaption(c, p, g4T("settings.computerUse.permissionsSection", "Permissions"))
				ui.Row(c).Gap(sgInlineX).Children(func() {
					perm := func(label string, ok bool) {
						cuBox(c, p, 0.3).Grow(1).Basis(0).MinWidth(0).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
							g4Sm(c, label, p.Foreground)
							cuStatusIcon(c, p, ok)
						})
					}
					perm(g4T("settings.computerUse.accessibility", "Accessibility"), st.perms != nil && st.perms.Accessibility)
					perm(g4T("settings.computerUse.screenRecording", "Screen Recording"), st.perms != nil && st.perms.ScreenRecording)
				})
				if st.perms != nil && st.perms.FocusGuard != nil && st.perms.FocusGuard.ArmFailures > 0 {
					sgNote(c, p.Destructive.Alpha(0.4), p.Destructive.Alpha(0.1)).Children(func() {
						ui.Icon(c, siCUShieldAlert).Size(11.375, 11.375).TextColor(p.Destructive).Margin(sgNoteIconY, 0, 0, 0).Shrink(0)
						ui.Column(c).Gap(sgTextY).Shrink(1).MinWidth(0).Children(func() {
							g4Text(c, g4T("settings.computerUse.focusGuardTitle", "Focus protection is not active"), textXs, 13, 500, p.Destructive)
							g4Xs(c, g4T("settings.computerUse.focusGuardBody", ""), p.Destructive.Alpha(0.9))
						})
					})
				}
				ui.Row(c).Gap(sgInlineX).AlignItems(ui.Center).Wrap().Children(func() {
					icon := siCUShieldCheck
					if st.granting {
						icon = siLoaderCircle
					}
					if g4Btn(c.Key("cu-grant"), p, g4B{v: g4Outline, sm: true, icon: icon, iconSize: 11.375, gap: 9.75, spin: st.granting,
						label: g4T("settings.computerUse.triggerAxDialog", "Trigger AX dialog"), disabled: st.granting}).Clicked() && !st.granting {
						a.cuGrant(st)
					}
					if g4Btn(c.Key("cu-refresh"), p, g4B{v: g4Outline, sm: true, icon: siCURefreshCw, iconSize: 11.375, gap: 9.75,
						label: g4T("common.refresh", "Refresh")}).Clicked() {
						// refreshPerms, refreshPing, refreshHelper.
						if available {
							a.cuLoadPerms(st)
							a.cuLoadPing(st)
						}
						a.cuLoad(st, true, false)
					}
					icon = siCUEye
					if st.testBusy {
						icon = siLoaderCircle
					}
					if g4Btn(c.Key("cu-test"), p, g4B{v: g4Outline, sm: true, icon: icon, iconSize: 11.375, gap: 9.75, spin: st.testBusy,
						label: g4T("settings.computerUse.testMySetup", "Test my setup"), disabled: st.testBusy}).Clicked() && !st.testBusy {
						a.cuRunTest(st)
					}
				})
				if st.testResult != "" {
					cuBox(c, p, 0.3).Children(func() {
						g4Xs(c, st.testResult, p.Foreground).Font(theme.FontMono).Grow(1)
					})
				}
			})

			// Toggles
			ui.Column(c).Gap(sgFieldY).Children(func() {
				strict := s.get("computerUseStrictApproval") == true
				logging := s.get("computerUseActionLogging") == true
				pip := s.get("computerUsePipEnabled") != false
				if cuToggle(c.Key("cu-strict"), p, siCULock, g4T("settings.computerUse.strictTitle", "Strict per-app approval"),
					g4T("settings.computerUse.strictDesc", ""), strict) {
					s.set("computerUseStrictApproval", !strict)
				}
				if cuToggle(c.Key("cu-log"), p, siCUShieldAlert, g4T("settings.computerUse.actionLogTitle", "Record action log"),
					g4T("settings.computerUse.actionLogDesc", ""), logging) {
					s.set("computerUseActionLogging", !logging)
				}
				if cuToggleMarked(c.Key("cu-pip"), p, "settings-cu-pip", siCUEye, g4T("settings.computerUse.pipTitle", "Picture-in-picture"),
					g4T("settings.computerUse.pipDesc", ""), pip) {
					s.set("computerUsePipEnabled", !pip)
					// Switching off retires the live panel immediately (both
					// Computer Use and browser mirrors when browserAutoPip
					// follows this setting).
					if pip {
						if s.raw("chat.browserAutoPip") == nil {
							a.bpPipRetireBrowser()
						}
						if a.client != nil {
							client, ctx := a.client, a.ctx
							go func() { _ = client.CUInvalidatePip(ctx, "computer:desktop") }()
						}
					}
				}
			})
		})

		// Approvals
		sCard(c, p, func() {
			ui.Row(c).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(sgInlineX).Children(func() {
				ui.Row(c).Gap(sgIconX).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, siCUShieldCheck).Size(13, 13).TextColor(p.MutedForeground)
					g4Text(c, g4T("settings.computerUse.approvedApps", "Approved apps"), 13, dnLH(13), 500, p.Foreground)
					g4Xs(c, fmt.Sprintf("(%d)", len(st.approvals)), p.MutedForeground)
				})
				if g4Btn(c.Key("cu-approvals-refresh"), p, g4B{v: g4Ghost, sm: true, icon: siCURefreshCw, iconSize: 11.375,
					tip: g4T("common.refresh", "Refresh"), iconOnly: true}).Clicked() {
					a.cuLoad(st, false, true)
				}
			})
			if len(st.approvals) == 0 {
				g4Sm(c, g4T("settings.computerUse.noApprovedApps", ""), p.MutedForeground)
				return
			}
			ui.Column(c).Children(func() {
				for i, ap := range st.approvals {
					row := ui.Row(c.Key(ap.BundleID)).Padding(sgRowPadY, 0).Gap(sgRowGapX).AlignItems(ui.Center).Justify(ui.SpaceBetween)
					if i > 0 {
						row.BorderWidth(sgRule, 0, 0, 0).BorderColor(p.Border.Alpha(0.6))
					}
					row.Children(func() {
						ui.Column(c).Shrink(1).MinWidth(0).Children(func() {
							name := ap.BundleID
							if ap.AppName != nil && *ap.AppName != "" {
								name = *ap.AppName
							}
							g4Sm(c, name, p.Foreground)
							g4Xs(c, ap.BundleID, p.MutedForeground).Font(theme.FontMono)
						})
						ui.Row(c).Gap(sgInlineX).AlignItems(ui.Center).Shrink(0).Children(func() {
							g4Xs(c, g4T("settings.computerUse.usedLast", "{{count}}× used · last {{last}}",
								"count", ap.UseCount, "last", cuRelative(ap.LastUsedAt)), p.MutedForeground)
							if g4Btn(c.Key("revoke"), p, g4B{v: g4Danger, sm: true, icon: siCUTrash2, iconSize: 11.375, gap: 9.75,
								label: g4T("settings.computerUse.revoke", "Revoke")}).Clicked() {
								st.revokeID, st.revoke.open = ap.BundleID, true
							}
						})
					})
				}
			})
		})
	})

	a.g4Modal(c, p, "cu-revoke", &st.revoke, true, func(panel ui.Element) {
		g4AlertHeader(c, p, g4T("settings.computerUse.revokeTitle", "Revoke approval?"), func() {
			g4Rich(c, textSm, 16.25, p.MutedForeground,
				g4T("settings.computerUse.revokeDesc1", ""), "`"+st.revokeID+"`", g4T("settings.computerUse.revokeDesc2", ""))
		})
		g4AlertFooter(c, func() {
			if g4Btn(c.Key("cu-revoke-cancel"), p, g4B{v: g4Outline, label: g4T("common.cancel", "Cancel")}).Clicked() {
				st.revoke.open = false
			}
			if g4Btn(c.Key("cu-revoke-ok"), p, g4B{v: g4Danger, label: g4T("settings.computerUse.revoke", "Revoke")}).Clicked() && st.revoke.open {
				st.revoke.open = false
				a.cuRevoke(st, st.revokeID)
			}
		})
	})
}

// cuToggle is ToggleRow: a muted/20 panel with the icon + title over the
// description, the Switch at the right. It reports a toggle.
func cuToggle(c *ui.Context, p *theme.Palette, icon *ui.SVG, title, desc string, on bool) bool {
	return cuToggleMarked(c, p, "", icon, title, desc, on)
}

func cuToggleMarked(c *ui.Context, p *theme.Palette, anchor string, icon *ui.SVG, title, desc string, on bool) bool {
	toggled := false
	box := cuBox(c, p, 0.2).AlignItems(ui.Start).Justify(ui.SpaceBetween).Gap(sgRowGapX).Children(func() {
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(sgTextY).Children(func() {
			ui.Row(c).Gap(sgIconX).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icon).Size(11.375, 11.375).TextColor(p.Foreground).Shrink(0)
				g4Text(c, title, textSm, 16.25, 500, p.Foreground)
			})
			g4Xs(c, desc, p.MutedForeground)
		})
		toggled = sSwitch(c, p, title, on)
	})
	if anchor != "" {
		a2Mark(c, p, anchor, box)
	}
	return toggled
}

func (a *App) cuGrant(st *cuState) {
	if a.client == nil {
		return
	}
	st.granting = true
	client, ctx := a.client, a.ctx
	go func() {
		err := client.CUGrant(ctx)
		a.update(func() {
			st.granting = false
			if err != nil {
				return
			}
			// Give the user a beat to react to the macOS dialog, then poll.
			time.AfterFunc(2500*time.Millisecond, func() { a.update(func() { a.cuLoadPerms(st) }) })
		})
	}()
}

func (a *App) cuRevoke(st *cuState, id string) {
	if a.client == nil || id == "" {
		return
	}
	client, ctx := a.client, a.ctx
	go func() {
		if err := client.CURevoke(ctx, id); err != nil {
			return
		}
		a.update(func() { a.cuLoad(st, false, true) })
	}()
}

// cuRunTest is runTest: status, then ping and permissions, as lines.
func (a *App) cuRunTest(st *cuState) {
	if a.client == nil {
		return
	}
	st.testBusy, st.testResult = true, ""
	client, ctx := a.client, a.ctx
	go func() {
		res := func() string {
			s, err := client.CUStatus(ctx)
			if err != nil {
				return "✗ " + err.Error()
			}
			if !s.Available {
				return g4T("settings.computerUse.helperNotFound", "✗ Helper binary not found.")
			}
			pg, err := client.CUPing(ctx)
			if err != nil {
				return "✗ " + err.Error()
			}
			pm, err := client.CUPermissions(ctx)
			if err != nil {
				return "✗ " + err.Error()
			}
			bits := []string{g4T("settings.computerUse.helperAlive", "✓ Helper v{{version}} alive (uptime {{uptime}}s)",
				"version", pg.Version, "uptime", pg.UptimeS)}
			if pm.Accessibility {
				bits = append(bits, g4T("settings.computerUse.axGranted", "✓ Accessibility permission granted"))
			} else {
				bits = append(bits, g4T("settings.computerUse.axMissing", "✗ Accessibility permission missing"))
			}
			if pm.ScreenRecording {
				bits = append(bits, g4T("settings.computerUse.srGranted", "✓ Screen Recording permission granted"))
			} else {
				bits = append(bits, g4T("settings.computerUse.srMissing", "✗ Screen Recording permission missing"))
			}
			return strings.Join(bits, "\n")
		}()
		a.update(func() { st.testBusy, st.testResult = false, res })
	}()
}
