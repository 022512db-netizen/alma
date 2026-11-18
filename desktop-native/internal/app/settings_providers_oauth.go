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

// provSignIn is RemoteSignInDialog's state: the prompts a plugin's
// sign-in listed while the server has no browser of its own.
type provSignIn struct {
	dismissed  map[string]bool
	prompt     *api.ProvSignInPrompt
	pres       presence
	open       bool
	pasted     string
	submitting bool
	err        string
	copied     bool
	copiedSeq  int
	polling    bool
	forID      string // the provider the polling is for
}

// provBtn is a Button size sm (h-8) with an optional leading icon, in
// one of the kit's variants; spin animates the icon.
func provBtn(c *ui.Context, p *theme.Palette, v btnVariant, icon *ui.SVG, spin bool, label string, disabled bool) ui.Element {
	b := ui.ButtonBase(c).Height(26).Padding(0, 9.75).Radius(swCardRadius).Justify(ui.Center).AlignItems(ui.Center).Gap(6.5).
		Label(label).Disabled(disabled).Shrink(0)
	hov := b.Hovered() && !disabled
	fg := p.Foreground
	switch v {
	case btnPrimary:
		bg := p.Primary
		if hov {
			bg = p.Primary.Alpha(0.9)
		}
		b.Background(bg).Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.05))
		fg = p.PrimaryForeground
	case btnOutline, btnOutlineSm:
		outlineSurface(b, p)
	case btnGhost:
		if hov {
			b.Background(p.Muted.Alpha(0.5))
		}
	}
	b.Transition(colorFade(hoverDuration))
	return b.Children(func() {
		if icon != nil {
			if spin {
				provSpinner(c, b, icon, 13, fg)
			} else {
				ui.Icon(c, icon).Size(13, 13).Shrink(0).TextColor(fg)
			}
		}
		if label != "" {
			ui.Text(c, label).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(fg).MaxLines(1)
		}
	})
}

// provSignInDialog is RemoteSignInDialog: polls the server's sign-in
// prompts every second while a plugin provider is connecting.
func (a *App) provSignInDialog(c *ui.Context, p *theme.Palette, st *provState) {
	s := &st.signin
	active := st.connecting != ""
	if !active {
		s.dismissed = nil
		s.forID = ""
		if s.prompt != nil {
			s.prompt, s.open = nil, false
		}
	} else if !s.polling && a.client != nil {
		s.polling = true
		s.forID = st.connecting
		client := a.client
		go func() {
			for {
				ps, err := client.ProvSignInPrompts(a.ctx)
				stop := false
				a.update(func() {
					if st.connecting == "" {
						s.polling = false
						stop = true
						return
					}
					if err != nil {
						return
					}
					var next *api.ProvSignInPrompt
					for i := range ps {
						if !s.dismissed[ps[i].ID] {
							next = &ps[i]
							break
						}
					}
					if next == nil {
						s.prompt, s.open = nil, false
						return
					}
					if s.prompt == nil || s.prompt.ID != next.ID {
						s.pasted, s.err, s.submitting, s.copied = "", "", false, false
					}
					s.prompt, s.open = next, true
				})
				if stop {
					return
				}
				select {
				case <-a.ctx.Done():
					return
				case <-time.After(time.Second):
				}
			}
		}()
	}
	pr := s.prompt
	if pr == nil && !s.pres.shown(false) {
		return
	}
	name := ""
	if x := st.byID(st.connecting); x != nil {
		name = x.Name
	}
	dismiss := func() {
		if s.prompt == nil {
			return
		}
		id := s.prompt.ID
		if s.dismissed == nil {
			s.dismissed = map[string]bool{}
		}
		s.dismissed[id] = true
		s.prompt, s.open = nil, false
		if a.client != nil {
			client := a.client
			go func() { _ = client.ProvCancelSignIn(a.ctx, id) }()
		}
	}
	wasOpen := s.open
	var view api.ProvSignInPrompt
	if pr != nil {
		view = *pr
	}
	finish := func() {
		if s.prompt == nil || strings.TrimSpace(s.pasted) == "" || s.submitting || a.client == nil {
			return
		}
		s.submitting, s.err = true, ""
		id, cb := s.prompt.ID, s.pasted
		client := a.client
		go func() {
			err := client.ProvCompleteSignIn(a.ctx, id, cb)
			a.update(func() {
				if err != nil {
					s.err = err.Error()
					s.submitting = false
				}
			})
		}()
	}
	a.provDialog(c, p, "prov-signin", &s.pres, &s.open, 416, func() {
		provDialogTitle(c, p, nil, provT("settings.providersUi.remoteSignIn.title", "name", name))
		provDialogDesc(c, p, provT("settings.providersUi.remoteSignIn.description"))
	}, func() {
		ui.Column(c.Key("signin-body")).Padding(3.25, 16.25).Gap(13).Children(func() {
			ui.Column(c.Key("open")).Gap(6.5).Children(func() {
				pre := ""
				if view.Kind == "callback" {
					pre = "1. "
				}
				ui.Text(c, pre+provT("settings.providersUi.remoteSignIn.openStep")).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(p.Foreground)
				ui.Row(c).Gap(6.5).AlignItems(ui.Center).Children(func() {
					ob := provBtn(c.Key("openbtn"), p, btnPrimary, nil, false, "", false)
					ob.Children(func() {
						ui.Text(c, provT("settings.providersUi.remoteSignIn.openButton")).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(p.PrimaryForeground)
						ui.Icon(c, siProvArrowUpRight).Size(13, 13).TextColor(p.PrimaryForeground)
					})
					if ob.Clicked() && view.URL != "" {
						openExternalWeb(view.URL)
					}
					icon, label := siProvCopy, provT("settings.providersUi.remoteSignIn.copyLink")
					if s.copied {
						icon, label = siProvCheck, provT("settings.providersUi.remoteSignIn.copied")
					}
					if provBtn(c.Key("copy"), p, btnGhost, icon, false, label, false).Clicked() {
						c.WriteClipboard(view.URL)
						s.copied = true
						s.copiedSeq++
						seq := s.copiedSeq
						go func() {
							time.Sleep(1500 * time.Millisecond)
							a.update(func() {
								if s.copiedSeq == seq {
									s.copied = false
								}
							})
						}()
					}
				})
			})
			if view.Kind == "callback" {
				ui.Column(c.Key("paste")).Gap(6.5).Children(func() {
					ui.Text(c, "2. "+provT("settings.providersUi.remoteSignIn.pasteStep")).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(p.Foreground)
					host := strings.TrimPrefix(strings.TrimPrefix(view.CallbackURL, "https://"), "http://")
					ui.Text(c, provT("settings.providersUi.remoteSignIn.pasteHint", "host", host)).FontSize(textSm).LineHeight(lhSm).TextColor(p.MutedForeground).Wrap()
					cb := view.CallbackURL
					if cb == "" {
						cb = "http://localhost"
					}
					in := provInput(c.Key("cb"), p, &s.pasted, cb+"?code=…").Font(theme.FontMono).FontSize(textXs)
					if in.Changed() {
						s.err = ""
					}
					if in.Submitted() {
						finish()
					}
					if s.err != "" {
						ui.Text(c, s.err).FontSize(textSm).LineHeight(lhSm).TextColor(p.Destructive).Wrap()
					}
				})
			} else {
				row := ui.Row(c.Key("waiting")).Gap(6.5).AlignItems(ui.Center)
				row.Children(func() {
					provSpinner(c, row, siProvLoader2, 11.375, p.MutedForeground)
					ui.Text(c, provT("settings.providersUi.remoteSignIn.waiting")).FontSize(textSm).LineHeight(lhSm).TextColor(p.MutedForeground)
				})
			}
		})
	}, func() {
		if provBtn(c.Key("cancel"), p, btnGhost, nil, false, provT("common.cancel"), s.submitting).Clicked() {
			dismiss()
		}
		if view.Kind == "callback" {
			var ic *ui.SVG
			if s.submitting {
				ic = siProvLoader2
			}
			if provBtn(c.Key("finish"), p, btnPrimary, ic, s.submitting, provT("settings.providersUi.remoteSignIn.finish"), strings.TrimSpace(s.pasted) == "" || s.submitting).Clicked() {
				finish()
			}
		}
	})
	// A backdrop click or Escape closed it: that is onOpenChange(false).
	if wasOpen && !s.open && s.prompt != nil {
		s.open = true
		dismiss()
	}
}

// ---- plugin providers ----

// provPluginAuth is the Connect / Add account flow
// (authenticatePluginProvider).
func (a *App) provPluginAuth(st *provState, id string, okKey, failKey string) {
	if a.client == nil || st.connecting == id { // disabled={connectingPluginProvider === provider.id}
		return
	}
	st.connecting = id
	client := a.client
	go func() {
		r, err := client.ProvAuthenticate(a.ctx, id)
		a.update(func() {
			st.connecting = ""
			switch {
			case err != nil:
				a.showError(provT(failKey))
			case r != nil && r.Success:
				a.showSuccess(provT(okKey), "")
				a.provLoad(st)
				a.provModelsChanged()
			case r != nil && !r.Cancelled:
				msg := r.Error
				if msg == "" {
					msg = provT(failKey)
				}
				a.showError(msg)
			}
		})
	}()
}

// provAsync runs fn off the UI goroutine and toasts its outcome.
func (a *App) provAsync(st *provState, fn func(*api.Client) error, okKey, failKey string, done func()) {
	if a.client == nil {
		return
	}
	client := a.client
	go func() {
		err := fn(client)
		a.update(func() {
			if done != nil {
				done()
			}
			if err != nil {
				a.showError(provT(failKey))
				return
			}
			a.showSuccess(provT(okKey), "")
			a.provLoad(st)
			a.provModelsChanged()
		})
	}()
}

// provPluginCard is a plugin provider's card.
func (a *App) provPluginCard(c *ui.Context, p *theme.Palette, st *provState, prov *api.ProvConfig) {
	id := prov.ID
	header := func() {
		ui.Row(c.Key("hdr")).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(13).Children(func() {
			ui.Row(c).Grow(1).MinWidth(0).Gap(6.5).AlignItems(ui.Center).Children(func() {
				provTitle(c, p, prov.Name).Tooltip(prov.Name)
				provListBadge(c, p, strings.ToUpper(provT("settings.providersUi.pluginBadge")))
				if prov.IsAuthenticated {
					provBadge(c, p, provT("settings.providersUi.connected"), true)
				} else {
					provBadge(c, p, provT("settings.providersUi.notConnected"), false)
				}
			})
			ui.Row(c).Shrink(0).Gap(6.5).AlignItems(ui.Center).Children(func() {
				if prov.IsAuthenticated {
					if provBtn(c.Key("logout"), p, btnOutline, siProvLogOut, false, provT("settings.providersUi.logout"), false).Clicked() {
						a.provAsync(st, func(cl *api.Client) error { return cl.ProvLogout(a.ctx, id) },
							"settings.providersUi.loggedOutSuccess", "settings.providersUi.logoutFailed", nil)
					}
					return
				}
				busy := st.connecting == id
				icon, label := siProvZap, provT("settings.providersUi.connect")
				if busy {
					icon, label = siProvLoader2, provT("settings.providersUi.connecting")
				}
				if provBtn(c.Key("connect"), p, btnPrimary, icon, busy, label, busy).Clicked() && !busy {
					a.provPluginAuth(st, id, "settings.providersUi.authSuccess", "settings.providersUi.authFailed")
				}
			})
		})
	}
	bg := p.Card
	if !p.Dark {
		bg = ui.Hex("#f8fafc")
	}
	ui.Column(c.Key("frame")).Grow(1).MinHeight(0).Padding(swCardPad).Radius(swCardRadius).Clip().
		Border(1, p.Border).Background(bg).
		Shadow(0, 1, 3, 0, ui.RGBA(0, 0, 0, 0.1)).Shadow(0, 1, 2, -1, ui.RGBA(0, 0, 0, 0.1)).Children(func() {
		header()
		ui.Scroll(c.Key("body")).Grow(1).MinHeight(0).Margin(13, -3.25, 0, -3.25).Children(func() {
			ui.Column(c).Padding(0, 3.25).Children(func() {
				if prov.Description != "" {
					ui.Text(c, prov.Description).FontSize(textSm).LineHeight(lhSm).TextColor(p.MutedForeground).Wrap()
				}
				ui.Column(c.Key("icon")).Margin(13, 0, 0, 0).Children(func() {
					provPickLabel(c, p, provT("settings.providersUi.icon"))
					if v, ok := a.provIconPicker(c, p, st, "icon-"+id, prov.Icon, true); ok {
						a.provSetIcon(st, id, v)
					}
				})
				if prov.SupportsMultiAccount && prov.IsAuthenticated {
					a.provAccounts(c, p, st, prov)
				}
				if prov.IsAuthenticated {
					ui.Column(c.Key("proxy")).Margin(13, 0, 0, 0).Children(func() {
						a.provProxySection(c, p, st, id, prov.Name, prov.Type, prov.Models, prov.SdkType)
					})
				}
				ui.Column(c.Key("models")).Margin(19.5, 0, 0, 0).Children(func() {
					a.provModelsSection(c, p, st, prov, provModelsCfg{
						title: provT("settings.providersUi.availableModels"), fetch: true, headerMb: 6.5, plugin: true,
						searchPh: provT("settings.providersUi.searchModelsPlaceholder"), loading: provT("settings.providersUi.loadingModels"),
						showing: "settings.providersUi.showingModelsEnabledFirst",
					})
				})
				if prov.PluginID != "" {
					ui.Column(c.Key("info")).Margin(13, 0, 0, 0).Padding(9.75).Radius(swCardRadius).Background(p.Muted.Alpha(0.5)).Children(func() {
						line := func(k, v string) {
							ui.Row(c.Key(k)).Gap(3.25).Wrap().Children(func() {
								ui.Text(c, provT(k)).FontSize(textXs).FontWeight(700).LineHeight(lhXs).TextColor(p.MutedForeground)
								ui.Text(c, v).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground)
							})
						}
						line("settings.providersUi.pluginIdLabel", prov.PluginID)
						at := prov.AuthType
						if at == "" {
							at = "N/A"
						}
						line("settings.providersUi.authTypeLabel", at)
					})
				}
			})
		})
	})
}

// provAccounts is the Multi-Account section.
func (a *App) provAccounts(c *ui.Context, p *theme.Palette, st *provState, prov *api.ProvConfig) {
	id := prov.ID
	ui.Column(c.Key("accounts")).Margin(13, 0, 0, 0).Gap(9.75).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
			sLabel(c, p, provT("settings.providersUi.connectedAccounts", "num", len(prov.Accounts)))
			ui.Row(c).Gap(6.5).AlignItems(ui.Center).Children(func() {
				busy := st.refreshing == id
				rb := provBtn(c.Key("refresh"), p, btnGhost, siProvRefreshCw, busy, "", busy).Tooltip(provT("settings.providersUi.refreshQuotasTitle"))
				if rb.Clicked() && !busy {
					st.refreshing = id
					a.provAsync(st, func(cl *api.Client) error { return cl.ProvRefreshQuotas(a.ctx, id) },
						"settings.providersUi.quotasRefreshed", "settings.providersUi.refreshQuotasFailed", func() { st.refreshing = "" })
				}
				adding := st.connecting == id
				icon, label := siProvPlus, provT("settings.providersUi.addAccount")
				if adding {
					icon, label = siProvLoader2, provT("settings.providersUi.adding")
				}
				if provBtn(c.Key("add"), p, btnOutline, icon, adding, label, adding).Clicked() && !adding {
					a.provPluginAuth(st, id, "settings.providersUi.accountAdded", "settings.providersUi.addAccountFailed")
				}
			})
		})
		if len(prov.Accounts) == 0 {
			return
		}
		ui.Scroll(c.Key("acc-list")).MaxHeight(162.5).Children(func() {
			ui.Column(c).Gap(6.5).Children(func() {
				for _, acc := range prov.Accounts {
					a.provAccountRow(c.Key("acc-"+acc.ID), p, st, prov, acc)
				}
			})
		})
	})
}

func (a *App) provAccountRow(c *ui.Context, p *theme.Palette, st *provState, prov *api.ProvConfig, acc api.ProvAccount) {
	id := prov.ID
	ui.Row(c).AlignItems(ui.Center).Justify(ui.SpaceBetween).Padding(9.75).Radius(swCardRadius).Border(1, p.Border).
		Background(p.Muted.Alpha(0.3)).Children(func() {
		ui.Row(c).Gap(9.75).AlignItems(ui.Center).Grow(1).MinWidth(0).Children(func() {
			if !a2Avatar(c, acc.AvatarURL, 26) { // a2_avatar.go: AvatarImage, else the fallback
				ui.Box(c).Size(26, 26).Radius(13).Background(p.Primary.Alpha(0.1)).Justify(ui.Center).AlignItems(ui.Center).Shrink(0).Children(func() {
					ui.Icon(c, siProvUser).Size(13, 13).TextColor(p.Foreground)
				})
			}
			ui.Column(c).Grow(1).MinWidth(0).Children(func() {
				name := acc.Email
				if name == "" {
					name = acc.Label
				}
				if name == "" {
					name = provT("settings.providersUi.accountFallback", "id", acc.ID)
				}
				ui.Text(c, name).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(p.Foreground).MaxLines(1).Ellipsis("…")
				if acc.Quota != nil && len(acc.Quota.Models) > 0 {
					a.provQuotaLine(c, p, st, acc)
				} else if acc.IsRateLimited {
					ui.Row(c.Key("rl")).Gap(3.25).AlignItems(ui.Center).Children(func() {
						ui.Icon(c, siProvClock).Size(9.75, 9.75).TextColor(spAmber500)
						s := provT("settings.providersUi.rateLimited")
						if acc.RateLimitResetAt > 0 {
							mins := math.Ceil((acc.RateLimitResetAt - float64(time.Now().UnixMilli())) / 1000 / 60)
							s += provT("settings.providersUi.rateLimitResets", "minutes", int(mins))
						}
						ui.Text(c, s).FontSize(textXs).LineHeight(lhXs).TextColor(spAmber500)
					})
				}
			})
		})
		only := len(prov.Accounts) <= 1
		tip := provT("settings.providersUi.removeAccount")
		if only {
			tip = provT("settings.providersUi.cannotRemoveOnlyAccount")
		}
		b := provBtn(c.Key("rm"), p, btnGhost, nil, false, "", only).Tooltip(tip)
		b.Children(func() { ui.Icon(c, siProvTrash2).Size(13, 13).TextColor(p.MutedForeground) })
		if b.Clicked() && !only {
			accID := acc.ID
			a.provAsync(st, func(cl *api.Client) error { return cl.ProvRemoveAccount(a.ctx, id, accID) },
				"settings.providersUi.accountRemoved", "settings.providersUi.removeAccountFailed", nil)
		}
	})
}

// provQuotaLine is the per-family summary; hovering it opens the w-80
// quota details card under it.
func (a *App) provQuotaLine(c *ui.Context, p *theme.Palette, st *provState, acc api.ProvAccount) {
	key := acc.ID
	row := ui.Row(c.Key("quota")).Margin(3.25, 0, 0, 0).Gap(6.5).AlignItems(ui.Center).Cursor(ui.CursorPointer)
	if row.Hovered() {
		st.hoverQ = key
	} else if st.hoverQ == key {
		st.hoverQ = ""
	}
	row.Children(func() {
		for _, s := range provSummarizeQuota(acc.Quota.Models) {
			ui.Row(c.Key(s.family)).Gap(1.625).AlignItems(ui.Center).Children(func() {
				ui.Text(c, s.family).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground)
				ui.Text(c, fmt.Sprintf("%v%%", s.pct)).FontSize(textXs).FontWeight(500).LineHeight(lhXs).TextColor(provQuotaColor(s.pct))
			})
		}
	})
	if st.hoverQ != key {
		return
	}
	ui.Column(c.Key("qdetails")).Width(260).Margin(6.5, 0, 0, 0).Padding(13).Gap(6.5).Radius(radiusMd).Border(1, p.Border).
		Background(p.Popover).Shadow(0, 4, 6, -1, ui.RGBA(0, 0, 0, 0.1)).Children(func() {
		ui.Text(c, provT("settings.providersUi.quotaDetails")).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(p.Foreground)
		ui.Column(c).Gap(3.25).Children(func() {
			for _, m := range acc.Quota.Models {
				ui.Row(c.Key(m.Name)).Gap(6.5).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
					ui.Text(c, strings.TrimPrefix(m.Name, "models/")).MaxWidth(130).FontSize(textXs).LineHeight(lhXs).
						TextColor(p.MutedForeground).MaxLines(1).Ellipsis("…").Tooltip(m.Name)
					ui.Row(c).Gap(4.875).AlignItems(ui.Center).Shrink(0).Children(func() {
						ui.Text(c, fmt.Sprintf("%v%%", m.Percentage)).FontSize(textXs).FontWeight(500).LineHeight(lhXs).TextColor(provQuotaColor(m.Percentage))
						ui.Text(c, provQuotaTime(m.ResetTime)).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground)
					})
				})
			}
		})
	})
}
