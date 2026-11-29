package app

import (
	"fmt"
	"net/url"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// MobileRelaySettings.tsx: Remote Access over the relay (enable/disable,
// a self-hosted relay, the Alma account token, the connection state, E2E
// encryption) and the pairing card (paired phones, the QR, the connect
// link with Copy/Regenerate). Status is polled every 3s.
//
// The remote-handoff block (window.almaRemoteHandoff: open another
// desktop's pairing link here) is drawn by hoSettingsBlock
// (handoff_settings.go), first in the card's stack.

func init() {
	settingsPages["mobileRelay"] = (*App).settingsMobileRelay
}

const (
	mobileRelayDefaultURL = "https://relay.alma.now"
	mobileRelayGuideURL   = "https://github.com/yetone/alma-relay"
	mobileRelayConnectURL = "https://community.alma.now/connect-desktop"
)

var (
	mobileRelayUnauthorizedRE = regexp.MustCompile(`(?i)token|sign in|account`)
	mobileRelayRelayRE        = regexp.MustCompile(`^https?://[^\s/]+`)
)

type mobileRelayState struct {
	poll   g5Poller
	status *api.MobileRelayStatus

	tokenInput, customRelayInput string
	showManualToken              bool
	showCustomRelay              bool
	busy                         bool
	err                          string
	copied, copyGen              int

	qrLink string
	qrImg  ui.ImageSource
}

func mobileRelayStr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// mobileRelayHost is relayHost(): the URL's host, or the URL as typed.
func mobileRelayHost(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return raw
	}
	return u.Host
}

// mobileRelayLastSeen is formatLastSeen: Intl.RelativeTimeFormat with
// numeric "auto" for en, zh and ja.
func mobileRelayLastSeen(at int64, justNow string) string {
	ms := time.Now().UnixMilli() - at
	if ms < 60_000 {
		return justNow
	}
	lang := i18n.Language()
	n, unit := int((float64(ms)/60_000)+0.5), "minute"
	if n >= 60 {
		n, unit = int(float64(n)/60+0.5), "hour"
		if n >= 24 {
			n, unit = int(float64(n)/24+0.5), "day"
		}
	}
	switch {
	case strings.HasPrefix(lang, "zh"):
		if unit == "day" && n == 1 {
			return "昨天"
		}
		if unit == "day" && n == 2 {
			return "前天"
		}
		return fmt.Sprintf("%d%s前", n, map[string]string{"minute": "分钟", "hour": "小时", "day": "天"}[unit])
	case strings.HasPrefix(lang, "ja"):
		if unit == "day" && n == 1 {
			return "昨日"
		}
		if unit == "day" && n == 2 {
			return "一昨日"
		}
		return fmt.Sprintf("%d %s前", n, map[string]string{"minute": "分", "hour": "時間", "day": "日"}[unit])
	}
	if unit == "day" && n == 1 {
		return "yesterday"
	}
	if n != 1 {
		unit += "s"
	}
	return fmt.Sprintf("%d %s ago", n, unit)
}

// mobileRelayPost is post(path, body): busy while it runs, its error
// shown, and the status refetched after a success.
func (a *App) mobileRelayPost(st *mobileRelayState, action string, body any, then func(ok bool)) {
	if a.client == nil || st.busy {
		return
	}
	st.busy, st.err = true, ""
	client := a.client
	go func() {
		err := client.MobileRelayPost(a.ctx, action, body)
		var r *api.MobileRelayStatus
		if err == nil {
			r, _ = client.MobileRelayStatus(a.ctx)
		}
		a.update(func() {
			st.busy = false
			if err != nil {
				st.err = err.Error()
			} else if r != nil {
				st.status = r
			}
			if then != nil {
				then(err == nil)
			}
		})
	}()
}

func (a *App) settingsMobileRelay(c *ui.Context, p *theme.Palette) {
	s := &a.sw
	st := pageState[mobileRelayState](s, "mobileRelay")
	T := i18n.T
	client := a.client
	st.poll.poll(a, 3*time.Second, func() func() {
		r, err := client.MobileRelayStatus(a.ctx)
		if err != nil {
			return nil
		}
		return func() { st.status = r }
	})
	status := st.status
	if status == nil {
		status = &api.MobileRelayStatus{}
	}
	state := status.State
	if state == "" {
		state = "stopped"
	}
	lastErr := mobileRelayStr(status.LastError)
	looksUnauthorized := state == "error" && mobileRelayUnauthorizedRE.MatchString(lastErr)
	relayURL := strings.TrimRight(status.ServerURL, "/")
	if relayURL == "" {
		relayURL = mobileRelayDefaultURL
	}
	usingCustom := relayURL != mobileRelayDefaultURL
	customURL := strings.TrimRight(strings.TrimSpace(st.customRelayInput), "/")
	customValid := mobileRelayRelayRE.MatchString(customURL) && customURL != relayURL

	xs := func(s string, fg ui.Color) ui.Element {
		return ui.Text(c, s).FontSize(textXs).LineHeight(lhXs).TextColor(fg)
	}
	medium := func(s string) ui.Element {
		return ui.Text(c, s).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(p.Foreground)
	}
	// busyIcon is {busy ? <Loader2 animate-spin/> : <icon/>}.
	busyIcon := func(icon *ui.SVG) (*ui.SVG, bool) {
		if st.busy {
			return siMobileRelayLoaderCircle, true
		}
		return icon, false
	}
	useCustom := func() {
		if !customValid {
			return
		}
		a.mobileRelayPost(st, "enable", map[string]any{"serverUrl": customURL}, func(ok bool) {
			if ok {
				st.customRelayInput, st.showCustomRelay = "", false
			}
		})
	}

	sgStack(c, func() {
		sCard(c.Key("mr-relay"), p, func() {
			ui.Column(c).Gap(sgFieldY).Children(func() {
				g5Hdr(c, p, siMobileRelaySmartphone, T("settings.mobileRelay.title", "Remote Access"), sgInlineX)
				ui.Column(c).Gap(sgTextY).Children(func() {
					webSearchText(c, p, T("settings.mobileRelay.description",
						"Control this Alma from your phone. The desktop keeps an outbound connection to a relay server, so no port forwarding is needed."))
					sDesc(c, p, T("settings.mobileRelay.betaNotice", "The mobile app and pairing flow are still being built; expect breaking changes."), 0)
				})
			})

			sStack(c, sgStackY, func() {
				// n1: 62685f9c Device name
				a.n1DeviceNameField(c, p, status.AutoDeviceName)
				a.hoSettingsBlock(c, p, st) // handoff_settings.go
				// Relay connection.
				ui.Row(c).Justify(ui.SpaceBetween).AlignItems(ui.Center).Gap(sgRowGapX).Children(func() {
					ui.Column(c).Shrink(1).MinWidth(0).Children(func() {
						medium(T("settings.mobileRelay.relayConnection", "Relay connection"))
						hint := T("settings.mobileRelay.officialRelayHint", "Uses the Alma relay ({{host}}).", "host", mobileRelayHost(mobileRelayDefaultURL))
						if usingCustom {
							hint = T("settings.mobileRelay.customRelayHint", "Uses your self-hosted relay ({{host}}).", "host", mobileRelayHost(relayURL))
						}
						xs(hint, p.MutedForeground).Margin(sgTextY, 0, 0, 0)
						ui.Row(c).Gap(sgStackY).AlignItems(ui.Center).Margin(sgTextY, 0, 0, 0).Children(func() {
							if g5TextLink(c.Key("mr-self-toggle"), p, T("settings.mobileRelay.selfHostedToggle", "Use a self-hosted relay")).Clicked() {
								st.showCustomRelay = !st.showCustomRelay
							}
							if usingCustom {
								if g5TextLink(c.Key("mr-official"), p, T("settings.mobileRelay.useOfficialRelay", "Switch back to the Alma relay")).Clicked() && !st.busy {
									a.mobileRelayPost(st, "enable", map[string]any{"serverUrl": mobileRelayDefaultURL}, nil)
								}
							}
						})
					})
					icon, spin := busyIcon(siMobileRelayPower)
					if status.Enabled {
						if g5Button(c.Key("mr-disable"), p, g5Btn{v: g5DestructiveOutline, icon: icon, iconGap: 4.875, spin: spin, disabled: st.busy},
							T("settings.mobileRelay.disable", "Disable")).Clicked() {
							a.mobileRelayPost(st, "disable", nil, nil)
						}
					} else {
						if g5Button(c.Key("mr-enable"), p, g5Btn{v: g5Primary, icon: icon, iconGap: 4.875, spin: spin, disabled: st.busy},
							T("settings.mobileRelay.enable", "Enable")).Clicked() {
							body := map[string]any{"serverUrl": relayURL}
							if tok := strings.TrimSpace(st.tokenInput); tok != "" {
								body["relayToken"] = tok
							}
							a.mobileRelayPost(st, "enable", body, nil)
						}
					}
				})

				if st.showCustomRelay {
					ui.Column(c).Gap(sgFieldY).Padding(sgListItemPad).Radius(swCardRadius).Border(1, p.Border).Children(func() {
						ui.Row(c).Gap(sgInlineX).AlignItems(ui.Center).Children(func() {
							ph := "https://relay.example.com"
							if usingCustom {
								ph = relayURL
							}
							in := g5Input(c.Key("mr-custom-url"), p, &st.customRelayInput, ph).Grow(1).Font(theme.FontMono).FontSize(textXs).OnTextKey(e2ImeEnter) // e2_ime.go
							if in.Submitted() {
								useCustom()
							}
							if g5Button(c.Key("mr-use-relay"), p, g5Btn{v: g5Primary, sm: true, disabled: st.busy || !customValid},
								T("settings.mobileRelay.useThisRelay", "Use this relay")).Clicked() {
								useCustom()
							}
						})
						// The hint with its inline "Deployment guide" link: the link
						// continues the paragraph, its external-link icon (gap-0.5,
						// size 11) an inline object after the label.
						ui.RichText(c, ui.Span{Text: T("settings.mobileRelay.selfHostedHint",
							"Deploy your own relay (Docker or Cloudflare Workers) behind HTTPS, then enter its address. Paired phones follow this desktop's relay; re-pair after switching. If your relay sets a registration key, paste it as the token below.") + " "}).
							FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).
							DrawObjects(func(pp *ui.Painter, _ int, r ui.Rect) {
								pp.Icon(siMobileRelayExternalLink, ui.Rect{X: r.X + 1.625, Y: r.Y + (r.H-11)/2, W: 11, H: 11}, p.Foreground)
							}).
							Children(func() {
								label := T("settings.mobileRelay.selfHostedGuide", "Deployment guide")
								l := ui.Link(c.Key("mr-guide"), label, mobileRelayGuideURL).TextColor(p.Foreground)
								if l.Hovered() {
									l.Underline()
								}
								l.Children(func() {
									ui.RichText(c.Key("icon"), ui.Span{Text: "\uFFFC", ObjectWidth: 12.625, ObjectHeight: 9.5, ObjectDescent: 1.5})
								})
							})
					})
				}

				// Alma account: required by the relay.
				ui.Column(c).Gap(sgFieldY).Padding(sgListItemPad).Radius(swCardRadius).Border(1, p.Border).Children(func() {
					ui.Row(c).Gap(sgIconX).AlignItems(ui.Center).Children(func() {
						ui.Icon(c, siMobileRelayKeyRound).Size(15, 15).TextColor(p.MutedForeground).Shrink(0)
						medium(T("settings.mobileRelay.account", "Alma account")).Grow(1).MinWidth(0)
						if status.HasToken {
							ui.Row(c).Gap(sgIconX).AlignItems(ui.Center).Shrink(0).Children(func() {
								ui.Icon(c, siMobileRelayCheck).Size(12, 12).TextColor(p.MutedForeground).Shrink(0)
								label := T("settings.mobileRelay.tokenSaved", "Saved")
								if e := mobileRelayStr(status.AccountEmail); e != "" {
									label = T("settings.mobileRelay.signedInAs", "Signed in as {{email}}", "email", e)
								}
								xs(label, p.MutedForeground)
							})
						}
					})
					if !status.HasToken {
						xs(T("settings.mobileRelay.accountHint",
							"Sign in once to authorize this desktop. The relay is free for Alma users and requires an account token before your phone can connect."),
							p.MutedForeground)
					}
					ui.Row(c).Gap(sgInlineX).AlignItems(ui.Center).Children(func() {
						icon, spin := busyIcon(siMobileRelayExternalLink)
						label := T("settings.mobileRelay.signInGoogle", "Sign in with Google")
						if status.HasToken {
							label = T("settings.mobileRelay.reSignIn", "Sign in again")
						}
						if g5Button(c.Key("mr-signin"), p, g5Btn{v: g5Primary, sm: true, icon: icon, iconGap: 4.875, spin: spin, disabled: st.busy}, label).Clicked() &&
							!st.busy && client != nil {
							st.busy, st.err = true, ""
							go func() {
								u, err := client.MobileRelayConnectAccount(a.ctx)
								if err == nil {
									openExternal(u)
								}
								a.update(func() {
									st.busy = false
									if err != nil {
										st.err = err.Error()
									}
								})
							}()
						}
						if g5TextLink(c.Key("mr-manual-toggle"), p, T("settings.mobileRelay.manualToken", "Paste a token manually")).AlignSelf(ui.Center).Clicked() {
							st.showManualToken = !st.showManualToken
						}
					})
					if st.showManualToken {
						sStack(c, sgFieldY, func() {
							ui.Row(c).Gap(sgInlineX).AlignItems(ui.Center).Children(func() {
								ph := T("settings.mobileRelay.tokenPlaceholder", "Paste your relay token")
								if status.HasToken {
									ph = "••••••••••••••••"
								}
								g5Input(c.Key("mr-token"), p, &st.tokenInput, ph).Grow(1).Font(theme.FontMono).FontSize(textXs).Password().Disabled(st.busy)
								tok := strings.TrimSpace(st.tokenInput)
								if g5Button(c.Key("mr-save-token"), p, g5Btn{v: g5Outline, sm: true, disabled: st.busy || tok == ""},
									T("settings.mobileRelay.saveToken", "Save")).Clicked() {
									a.mobileRelayPost(st, "token", map[string]any{"relayToken": tok}, func(bool) { st.tokenInput = "" })
								}
							})
							mobileRelayLinkButton(c.Key("mr-get-token"), p, siMobileRelayExternalLink,
								T("settings.mobileRelay.getToken", "Get a token from your Alma account"), func() { openExternal(mobileRelayConnectURL) })
						})
					}
					if looksUnauthorized {
						xs(T("settings.mobileRelay.tokenRequired", "The relay needs a valid account token. Sign in to reconnect."), p.Destructive)
					}
				})

				// Status.
				ui.Row(c).Justify(ui.SpaceBetween).AlignItems(ui.Center).Children(func() {
					webSearchText(c, p, T("settings.mobileRelay.status", "Status"))
					ui.Row(c).Gap(sgIconX).AlignItems(ui.Center).Children(func() {
						dot := p.MutedForeground.Alpha(0.4)
						label := T("settings.mobileRelay.state.stopped", "Off")
						switch state {
						case "connecting":
							dot, label = p.MutedForeground, T("settings.mobileRelay.state.connecting", "Connecting…")
						case "connected":
							dot, label = g5Green500, T("settings.mobileRelay.state.connected", "Connected")
						case "error":
							dot, label = p.Destructive, T("settings.mobileRelay.state.error", "Error")
						case "replaced":
							dot, label = g5Amber500, T("settings.mobileRelay.state.replaced", "Taken over")
						}
						g5Dot(c, dot)
						medium(label)
					})
				})
				if state == "error" && lastErr != "" && !looksUnauthorized {
					xs(lastErr, p.Destructive).Selectable()
				}
				if state == "replaced" {
					ui.Row(c).Justify(ui.SpaceBetween).AlignItems(ui.Start).Gap(sgRowGapX).Children(func() {
						xs(T("settings.mobileRelay.replaced",
							"Another Alma desktop signed in with this pairing and is now serving your phone. This one stays disconnected so the two don’t keep replacing each other."),
							p.MutedForeground).Shrink(1).MinWidth(0)
						icon, spin := busyIcon(siMobileRelayRefreshCw)
						if g5Button(c.Key("mr-reconnect"), p, g5Btn{v: g5Outline, sm: true, icon: icon, iconGap: 4.875, spin: spin, disabled: st.busy},
							mobileRelayThisMacT("settings.mobileRelay.reconnect", "Use this Mac", "settings.mobileRelay.reconnectComputer", "Use this computer")).Shrink(0).Clicked() {
							a.mobileRelayPost(st, "reconnect", nil, nil)
						}
					})
				}
				if st.err != "" {
					xs(st.err, p.Destructive).Selectable()
				}

				// End-to-end encryption.
				ui.Row(c).Justify(ui.SpaceBetween).AlignItems(ui.Start).Gap(sgRowGapX).Padding(sgStackY, 0, 0, 0).
					Border(1, p.Border).BorderWidth(1, 0, 0, 0).Children(func() {
					ui.Row(c).Gap(sgListItemPad).AlignItems(ui.Start).Shrink(1).MinWidth(0).Children(func() {
						ui.Icon(c, siMobileRelayShieldCheck).Size(18, 18).TextColor(p.MutedForeground).Shrink(0).Margin(sgTextY, 0, 0, 0)
						ui.Column(c).Shrink(1).MinWidth(0).Children(func() {
							medium(T("settings.mobileRelay.e2eTitle", "End-to-end encryption"))
							xs(mobileRelayThisMacT("settings.mobileRelay.e2eDescription",
								"Encrypt all traffic between your phone and this Mac so the relay server only ever sees ciphertext. Changing this re-pairs your phone.",
								"settings.mobileRelay.e2eDescriptionComputer",
								"Encrypt all traffic between your phone and this computer so the relay server only ever sees ciphertext. Changing this re-pairs your phone."),
								p.MutedForeground).Margin(sgTextY, 0, 0, 0)
						})
					})
					on := status.E2EEncryption == nil || *status.E2EEncryption
					if w7DisabledSwitch(c.Key("mr-e2e"), p, T("settings.mobileRelay.e2eTitle", "End-to-end encryption"), on, st.busy) { // w7_misc.go
						a.mobileRelayPost(st, "e2e", map[string]any{"enabled": !on}, nil)
					}
				})
			})
		})

		link := mobileRelayStr(status.PairingLink)
		if !status.Enabled || link == "" {
			st.qrLink, st.qrImg = "", nil
			return
		}
		if st.qrLink != link {
			st.qrLink, st.qrImg = link, nil
			if q := mobileRelayQREncode(link); q != nil {
				if img, err := ui.DecodeImage(mobileRelayQRPNG(q, 480, 2)); err == nil {
					st.qrImg = img
				}
			}
		}
		sCard(c.Key("mr-pair"), p, func() {
			desc := T("settings.mobileRelay.pairDescription",
				"Scan with your phone camera to open Alma and connect, or paste the URL into Alma → Settings → Connection.")
			if status.E2EEncryption != nil && *status.E2EEncryption {
				desc = T("settings.mobileRelay.pairDescriptionE2E",
					"Scan with your phone camera to open Alma and connect over an encrypted channel. The QR code carries the secret key, so show it only to your own phone.")
			}
			sgIconHead(c, p, siMobileRelayQrCode, T("settings.mobileRelay.pairTitle", "Pair your phone"), desc)
			sStack(c, sgStackY, func() {
				// n1: a1b65834 removable phones (was mobileRelayPhonesList), e5602717 firewall hint
				a.n1PairedPhones(c, p, status.Phones, a.n1MRRefresh(st))
				a.y1LanFirewallHint(c, p, status.LanFirewall, a.n1MRRefresh(st)) // y1_firewall.go: + Windows
				if st.qrImg != nil {
					ui.Row(c).Justify(ui.Center).Children(func() {
						ui.Box(c).Padding(sgListItemPad).Radius(swCardRadius).Background(ui.Hex("#ffffff")).Border(1, p.Border).Children(func() {
							ui.Image(c, st.qrImg).Size(169, 169).Fit(ui.Contain)
						})
					})
				}
				code := mobileRelayStr(status.ConnectURL)
				if code == "" {
					code = link
				}
				ui.Row(c).Gap(sgInlineX).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Grow(1).MinWidth(0).Padding(sgFieldY, sgInputPadX).Radius(swCardRadius).Background(p.Muted).Tooltip(code).Children(func() {
						ui.Text(c, code).Font(theme.FontMono).FontSize(textXs).LineHeight(lhXs).TextColor(p.Foreground).
							MaxLines(1).Ellipsis("…").Selectable()
					})
					icon, label := siMobileRelayCopy, T("common.copy", "Copy")
					if st.copied != 0 {
						icon, label = siMobileRelayCheck, T("common.copied", "Copied")
					}
					if g5Button(c.Key("mr-copy"), p, g5Btn{v: g5Outline, sm: true, icon: icon, iconGap: 4.875}, label).Clicked() {
						c.WriteClipboard(code)
						st.copyGen++
						gen := st.copyGen
						st.copied = gen
						time.AfterFunc(2*time.Second, func() {
							a.update(func() {
								if st.copied == gen {
									st.copied = 0
								}
							})
						})
					}
					ricon, spin := busyIcon(siMobileRelayRefreshCw)
					if g5Button(c.Key("mr-regen"), p, g5Btn{v: g5DestructiveOutline, sm: true, icon: ricon, iconGap: 4.875, spin: spin, disabled: st.busy},
						T("settings.mobileRelay.regenerate", "Regenerate")).Clicked() && !st.busy {
						a.g5Confirm(T("settings.mobileRelay.regenerateConfirm", "Regenerate the connect code? Paired phones will lose access until they re-pair."), func() {
							a.mobileRelayPost(st, "regenerate", nil, nil)
						})
					}
				})
				sDesc(c, p, T("settings.mobileRelay.secretHint",
					"This link grants full access to this Alma. Share it only with your own devices; regenerate it to revoke access."), 0)
			})
		})
	})
}

// mobileRelayLinkButton is Button variant="link" size="sm" className="h-auto
// px-0 text-xs" with a 12px icon (forced to the button's 13) and mr-1: the
// density still gives it the sm min-height.
func mobileRelayLinkButton(c *ui.Context, p *theme.Palette, icon *ui.SVG, label string, onClick func()) {
	b := ui.ButtonBase(c).Label(label).Row().Gap(sgInlineX).AlignItems(ui.Center).AlignSelf(ui.Start).MinHeight(26).Padding(0, sgChipPadX)
	if b.Clicked() {
		onClick()
	}
	b.Children(func() {
		ui.Icon(c, icon).Size(13, 13).TextColor(p.Primary).Shrink(0)
		t := ui.Text(c, label).FontSize(textXs).LineHeight(lhXs).TextColor(p.Primary)
		if b.Hovered() {
			t.Underline()
		}
	})
}

// mobileRelayPhonesList is PairedPhones.
func mobileRelayPhonesList(c *ui.Context, p *theme.Palette, phones *api.MobileRelayPhones) {
	T := i18n.T
	if phones == nil || (!phones.ConnectedNow && phones.LastSeenAt == nil && len(phones.Devices) == 0) {
		ui.Row(c).Gap(sgListItemPad).AlignItems(ui.Center).Padding(sgFieldY, sgListItemPad).Radius(swCardRadius).Border(1, p.Border).BorderStyle(ui.BorderDashed).Children(func() {
			ui.Icon(c, siMobileRelaySmartphone).Size(16, 16).TextColor(p.MutedForeground.Alpha(0.7)).Shrink(0)
			ui.Text(c, T("settings.mobileRelay.phones.none", "No phone has connected yet — scan the code below with your phone.")).
				FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).Grow(1).MinWidth(0)
		})
		return
	}
	justNow := T("settings.mobileRelay.phones.justNow", "just now")
	unnamed := T("settings.mobileRelay.phones.unnamed", "Your phone")
	type row struct {
		name, detail string
		connected    bool
		lastSeenAt   *int64
	}
	var rows []row
	if len(phones.Devices) > 0 {
		best := 0
		for i, d := range phones.Devices {
			if i > 0 && mobileRelayI64(d.LastSeenAt) > mobileRelayI64(phones.Devices[best].LastSeenAt) {
				best = i
			}
		}
		for i, d := range phones.Devices {
			r := row{name: mobileRelayStr(d.Name), connected: phones.ConnectedNow && i == best, lastSeenAt: d.LastSeenAt}
			if r.name == "" {
				r.name = unnamed
			}
			if v := mobileRelayStr(d.AppVersion); v != "" {
				r.detail = "Alma " + v
			}
			if r.lastSeenAt == nil {
				r.lastSeenAt = phones.LastSeenAt
			}
			rows = append(rows, r)
		}
	} else {
		rows = []row{{name: unnamed, connected: phones.ConnectedNow, lastSeenAt: phones.LastSeenAt}}
	}
	ui.Column(c).Radius(swCardRadius).Border(1, p.Border).Children(func() {
		for i, r := range rows {
			el := ui.Row(c.Key(fmt.Sprint(i))).Gap(sgListItemPad).AlignItems(ui.Center).Padding(sgFieldY, sgListItemPad)
			if i > 0 {
				el.Border(1, p.Border).BorderWidth(1, 0, 0, 0)
			}
			el.Children(func() {
				ui.Icon(c, siMobileRelaySmartphone).Size(16, 16).TextColor(p.MutedForeground).Shrink(0)
				ui.Row(c).Grow(1).MinWidth(0).Gap(sgBadgeX).AlignItems(ui.Baseline).Children(func() {
					ui.Text(c, r.name).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(p.Foreground).
						MaxLines(1).Ellipsis("…").Shrink(1).MinWidth(0)
					if r.detail != "" {
						ui.Text(c, r.detail).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).Shrink(0)
					}
				})
				ui.Row(c).Gap(sgIconX).AlignItems(ui.Center).Shrink(0).Children(func() {
					if r.connected {
						g5Dot(c, g5Green500)
						ui.Text(c, T("settings.mobileRelay.phones.connectedNow", "Connected now")).FontSize(textXs).FontWeight(500).
							LineHeight(lhXs).TextColor(p.Foreground)
					} else if r.lastSeenAt != nil {
						ui.Text(c, T("settings.mobileRelay.phones.lastSeen", "Last seen {{when}}", "when", mobileRelayLastSeen(*r.lastSeenAt, justNow))).
							FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground)
					}
				})
			})
		}
	})
}

func mobileRelayI64(v *int64) int64 {
	if v == nil {
		return 0
	}
	return *v
}

// mobileRelayThisMacT is the text that says "this Mac" on macOS and "this
// computer" elsewhere.
func mobileRelayThisMacT(macKey, macFallback, key, fallback string) string {
	if runtime.GOOS == "darwin" {
		return i18n.T(macKey, macFallback)
	}
	return i18n.T(key, fallback)
}
