package app

import (
	"errors"
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// ChromeRelaySettings.tsx: the extension's connection status (polled
// every 3s), the auth token (copy, regenerate), Launch Chrome with the
// extension preloaded, the collapsible manual install steps and the
// attached tabs.

func init() {
	settingsPages["chromeRelay"] = (*App).settingsChromeRelay
}

type chromeRelayState struct {
	poll        g5Poller
	status      *api.ChromeRelayStatus
	tokenLoaded bool
	tokenBusy   bool
	token       string

	copied, copiedToken     int // generation of the 2s "Copied" flash; 0 = off
	copyGen                 int
	regenerating, launching bool
	showManual              bool
	launchError             string
}

// chromeRelayFlash sets *flag for 2s (setCopied(true) … setTimeout).
func (a *App) chromeRelayFlash(st *chromeRelayState, flag *int) {
	st.copyGen++
	gen := st.copyGen
	*flag = gen
	time.AfterFunc(2*time.Second, func() {
		a.update(func() {
			if *flag == gen {
				*flag = 0
			}
		})
	})
}

func (a *App) settingsChromeRelay(c *ui.Context, p *theme.Palette) {
	s := &a.sw
	st := pageState[chromeRelayState](s, "chromeRelay")
	T := i18n.T
	client := a.client
	st.poll.poll(a, 3*time.Second, func() func() {
		r, err := client.ChromeRelayStatus(a.ctx)
		if err != nil {
			return nil
		}
		return func() { st.status = r }
	})
	if !st.tokenLoaded && !st.tokenBusy && client != nil {
		st.tokenBusy = true
		go func() {
			tok, err := client.ChromeRelayToken(a.ctx)
			a.update(func() {
				st.tokenBusy = false
				st.tokenLoaded = true
				if err == nil {
					st.token = tok
				}
			})
		}()
	}
	status := st.status
	if status == nil {
		status = &api.ChromeRelayStatus{}
	}
	masked := "--------"
	if st.token != "" {
		masked = st.token[:min(8, len(st.token))] + "..."
	}
	hdr := func(icon *ui.SVG, title string) {
		g5Hdr(c, p, icon, title, 9.75).Margin(0, 0, 13, 0)
	}
	mono := func(s string, size, lh float32, fg ui.Color) ui.Element {
		return ui.Text(c, s).Font(theme.FontMono).FontSize(size).LineHeight(lh).TextColor(fg)
	}
	copyLabel := func(on bool) (*ui.SVG, string) {
		if on {
			return siChromeRelayCheck, T("settings.chromeRelay.copied", "Copied")
		}
		return siChromeRelayCopy, T("settings.chromeRelay.copy", "Copy")
	}

	ui.Column(c).Gap(19.5).Children(func() {
		sCard(c.Key("cr-status"), p, func() {
			hdr(siChromeRelayMonitorSmartphone, T("settings.chromeRelay.connectionStatus", "Connection Status"))
			sStack(c, 9.75, func() {
				ui.Row(c).Justify(ui.SpaceBetween).AlignItems(ui.Center).Children(func() {
					webSearchText(c, p, T("settings.chromeRelay.status", "Status"))
					ui.Row(c).Gap(6.5).AlignItems(ui.Center).Children(func() {
						dot, label := g5Red500, T("settings.chromeRelay.disconnected", "Disconnected")
						if status.Connected {
							dot, label = g5Green500, T("settings.chromeRelay.connected", "Connected")
						}
						g5Dot(c, dot)
						ui.Text(c, label).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(p.Foreground)
					})
				})
				ui.Row(c).Justify(ui.SpaceBetween).AlignItems(ui.Center).Children(func() {
					webSearchText(c, p, T("settings.chromeRelay.attachedTabs", "Attached Tabs"))
					mono(fmt.Sprint(len(status.AttachedTabs)), textSm, lhSm, p.Foreground)
				})
			})
		})

		sCard(c.Key("cr-token"), p, func() {
			hdr(siChromeRelayExternalLink, T("settings.chromeRelay.authToken", "Auth Token"))
			sStack(c, 13, func() {
				ui.Row(c).Gap(9.75).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Grow(1).MinWidth(0).Height(swControlH).Padding(6.5, 9.75).Radius(swCardRadius).Background(p.Muted).Children(func() {
						mono(masked, textSm, lhSm, p.Foreground).Selectable()
					})
					icon, label := copyLabel(st.copiedToken != 0)
					if g5Button(c.Key("cr-copy-token"), p, g5Btn{v: g5Outline, sm: true, icon: icon, iconGap: 4.875, disabled: st.token == ""}, label).Clicked() && st.token != "" {
						c.WriteClipboard(st.token)
						a.chromeRelayFlash(st, &st.copiedToken)
					}
					ricon := siChromeRelayRefreshCw
					if g5Button(c.Key("cr-regen"), p, g5Btn{v: g5DestructiveOutline, sm: true, icon: ricon, iconGap: 4.875, spin: st.regenerating,
						disabled: st.regenerating}, T("settings.chromeRelay.regenerate", "Regenerate")).Clicked() && !st.regenerating && client != nil {
						a.g5Confirm(T("settings.chromeRelay.regenerateConfirm", ""), func() {
							st.regenerating = true
							go func() {
								tok, err := client.ChromeRelayRegenerateToken(a.ctx)
								a.update(func() {
									st.regenerating = false
									if err == nil && tok != "" {
										st.token = tok
									}
								})
							}()
						})
					}
				})
				sDesc(c, p, T("settings.chromeRelay.tokenDescription", ""), 0)
			})
		})

		sCard(c.Key("cr-launch"), p, func() {
			hdr(siChromeRelayChrome, T("settings.chromeRelay.launchChrome", "Launch Chrome"))
			sStack(c, 13, func() {
				sDesc(c, p, T("settings.chromeRelay.launchDescription", ""), 0)
				fg := g5Yellow600
				if p.Dark {
					fg = g5Yellow400
				}
				ui.Box(c).Padding(6.5, 9.75).Radius(swCardRadius).Background(g5Yellow500.Alpha(0.1)).Border(1, g5Yellow500.Alpha(0.3)).Children(func() {
					ui.Text(c, T("settings.chromeRelay.closeChromeFirst", "")).FontSize(textXs).LineHeight(lhXs).TextColor(fg)
				})
				ui.Row(c).Children(func() {
					icon, label := siChromeRelayChrome, T("settings.chromeRelay.launchWithExtension", "Launch Chrome with Extension")
					if st.launching {
						icon, label = siChromeRelayLoaderCircle, T("settings.chromeRelay.launching", "Launching...")
					}
					if g5Button(c.Key("cr-launch-btn"), p, g5Btn{v: g5Outline, icon: icon, iconGap: 6.5, spin: st.launching,
						disabled: st.launching || client == nil}, label).Clicked() && !st.launching && client != nil {
						st.launching, st.launchError = true, ""
						go func() {
							err := client.ChromeRelayLaunchChrome(a.ctx)
							a.update(func() {
								st.launching = false
								var le *api.ChromeRelayLaunchError
								switch {
								case err == nil:
								case errors.As(err, &le):
									switch le.Code {
									case "LOAD_EXTENSION_UNSUPPORTED":
										st.launchError = T("settings.chromeRelay.launchUnsupported", "")
									case "CHROME_NOT_FOUND":
										st.launchError = T("settings.chromeRelay.launchNotFound", "")
									default:
										st.launchError = T("settings.chromeRelay.launchFailed", "")
									}
									st.showManual = true
								default:
									st.launchError = T("settings.chromeRelay.launchFailed", "")
								}
							})
						}()
					}
				})
				if st.launchError != "" {
					ui.Text(c, st.launchError).FontSize(textXs).LineHeight(lhXs).TextColor(p.Destructive)
				}
			})
		})

		sCard(c.Key("cr-manual"), p, func() {
			b := ui.ButtonBase(c.Key("cr-manual-toggle")).Justify(ui.SpaceBetween).AlignItems(ui.Center).
				Label(T("settings.chromeRelay.manualInstall", "Manual Install"))
			if b.Clicked() {
				st.showManual = !st.showManual
			}
			b.Children(func() {
				g5Hdr(c, p, siChromeRelayExternalLink, T("settings.chromeRelay.manualInstall", "Manual Install"), 9.75)
				chev := siChromeRelayChevronDown
				if st.showManual {
					chev = siChromeRelayChevronUp
				}
				ui.Icon(c, chev).Size(18, 18).TextColor(p.MutedForeground).Shrink(0)
			})
			if !st.showManual {
				return
			}
			// mt-4 on top of the Card's gap.
			sStack(c, 13, func() {
				// The labels are bare inline spans: an 11.75 line box with the
				// glyphs low in it.
				sStack(c, 6.5, func() {
					sLabel(c, p, T("settings.chromeRelay.extensionPath", "Extension Path")).Margin(1.5, 0, -6, 0)
					ui.Row(c).Gap(6.5).AlignItems(ui.Center).Children(func() {
						path := status.ExtensionPath
						if path == "" {
							path = status.ExtensionError // n1: 3913611c
						}
						if path == "" {
							path = T("settings.chromeRelay.loading", "Loading...")
						}
						ui.Box(c).Grow(1).MinWidth(0).Padding(6.5, 9.75).Radius(swCardRadius).Background(p.Muted).Children(func() {
							mono(path, textXs, lhXs, p.Foreground).Selectable()
						})
						icon, label := copyLabel(st.copied != 0)
						if g5Button(c.Key("cr-copy-path"), p, g5Btn{v: g5Outline, sm: true, icon: icon, iconGap: 4.875,
							disabled: status.ExtensionPath == ""}, label).Clicked() && status.ExtensionPath != "" {
							c.WriteClipboard(status.ExtensionPath)
							a.chromeRelayFlash(st, &st.copied)
						}
					})
				})
				sStack(c, 6.5, func() {
					sLabel(c, p, T("settings.chromeRelay.steps", "Steps")).Margin(1.5, 0, -6, 0)
					sStack(c, 6.5, func() {
						muted := p.MutedForeground
						span := func(s string) ui.Span {
							return ui.Span{Text: s, Size: textSm, Color: muted}
						}
						strong := func(s string) ui.Span {
							return ui.Span{Text: s, Size: textSm, Weight: 700, Color: muted}
						}
						li := func(n int, spans ...ui.Span) {
							all := append([]ui.Span{span(fmt.Sprintf("%d. ", n))}, spans...)
							ui.RichText(c, all...).LineHeight(lhSm)
						}
						li(1, span(T("settings.chromeRelay.step1", "")))
						li(2, span(T("settings.chromeRelay.step2", "")+" "),
							ui.Span{Text: " chrome://extensions ", Font: theme.FontMono, Size: textXs, Color: muted,
								Background: p.Muted, Radius: 3.25})
						li(3, span(T("settings.chromeRelay.step3Before", "")+" "), strong("Developer mode"),
							span(" "+T("settings.chromeRelay.step3After", "")))
						li(4, span(T("settings.chromeRelay.step4Before", "")+" "), strong("Load unpacked"),
							span(" "+T("settings.chromeRelay.step4After", "")))
						li(5, span(T("settings.chromeRelay.step5", "")))
					})
				})
			}).Margin(13, 0, 0, 0)
		})

		sCard(c.Key("cr-tabs"), p, func() {
			hdr(siChromeRelayMonitorSmartphone, T("settings.chromeRelay.attachedTabs", "Attached Tabs"))
			if len(status.AttachedTabs) == 0 {
				webSearchText(c, p, T("settings.chromeRelay.none", "(none)"))
				return
			}
			ui.Row(c).Wrap().Gap(6.5).Children(func() {
				for _, id := range status.AttachedTabs {
					ui.Box(c.Key(fmt.Sprint(id))).Padding(3.25, 8.125).Radius(swCardRadius).Background(p.Muted).Children(func() {
						mono(T("settings.chromeRelay.tab", "Tab {{id}}", "id", id), textSm, lhSm, p.Foreground)
					})
				}
			})
		})
	})
}
