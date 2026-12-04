package app

// The project-handoff block of Remote Access settings
// (MobileRelaySettings.tsx, {window.almaRemoteHandoff && …}): saved hosts
// (Open / Forget), the pairing-link field, "Remember this host" with an
// optional name, "Open project handoff", and the security note. Errors go
// to the page's shared error line (mobileRelayState.err), as setError does.

import (
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

type hoState struct {
	asked      bool
	hosts      []hoHost
	canRemem   bool
	link       string
	label      string
	remember   bool
	busy       bool
	openingID  string
	hostsGen   int
	rememberOK bool // canRemember answered
	// open folds the card; until clicked (openSet) it is open only with
	// remembered hosts.
	open, openSet bool
}

// hoStoreFn is the store the block uses (tests swap it).
var hoStoreFn = hoHosts

// hoRefresh is refreshSavedHosts (and the canRemember SWR, once).
func (a *App) hoRefresh(st *hoState) {
	st.hostsGen++
	gen := st.hostsGen
	ask := !st.rememberOK
	go func() {
		s := hoStoreFn()
		hosts := s.list()
		can := st.canRemem
		if ask {
			can = s.canRemember()
		}
		a.update(func() {
			if gen == st.hostsGen {
				st.hosts = hosts
			}
			st.canRemem, st.rememberOK = can, true
		})
	}()
}

// hoSettingsBlock is its own card on the Remote Access page, under the
// connection; errLine draws the page's error when it came from here.
func (a *App) hoSettingsBlock(c *ui.Context, p *theme.Palette, mr *mobileRelayState, errLine func()) {
	st := pageState[hoState](&a.sw, "handoff")
	if !st.asked {
		st.asked = true
		a.hoRefresh(st)
	}
	T := i18n.T
	xs := func(s string, fg ui.Color) ui.Element {
		return ui.Text(c, s).FontSize(textXs).LineHeight(lhXs).TextColor(fg)
	}
	// Folded until opened, or while no host is remembered: most people
	// pair a phone here and never hand a project off.
	open := len(st.hosts) > 0
	if st.openSet {
		open = st.open
	}
	sCard(c.Key("ho-block"), p, func() {
		title := T("remoteHandoff.title", "Continue projects on another computer")
		b := ui.ButtonBase(c.Key("ho-toggle")).Row().Gap(sgInlineX).AlignItems(ui.Center).Label(title)
		deg := float32(-90)
		if open {
			deg = 0
		}
		deg = b.AnimateWith(advChevKey{}, deg, hoverDuration, a2PulseEase)
		b.Children(func() {
			ui.Icon(c, hoMonitor).Size(20, 20).TextColor(p.MutedForeground).Shrink(0)
			sH3(c, p, title, 0).Grow(1).Shrink(1).MinWidth(0)
			ui.Icon(c, siChevronDown).Size(16, 16).TextColor(p.MutedForeground).Rotate(deg).Shrink(0)
		})
		if b.Clicked() {
			st.openSet, st.open = true, !open
			open = !open
		}
		if !open {
			return
		}
		xs(T("remoteHandoff.description", "Enable Remote Access and end-to-end encryption on your original host, then paste its pairing link here. A separate window uses that host's projects, conversations, models, skills and MCP. Uploads go to the host; downloads go to this PC. The host must stay online."), p.MutedForeground)

		if len(st.hosts) > 0 {
			ui.Column(c.Key("ho-hosts")).Radius(swCardRadius).Border(1, p.Border).Clip().Children(func() {
				for i, h := range st.hosts {
					ui.Column(c.Key("ho-host-" + h.ID)).Children(func() { a.hoHostRow(c, p, st, mr, h, i > 0) })
				}
			})
		}

		a.gd1RemoteLaunchFields(c, p, len(st.hosts))

		ph := T("remoteHandoff.placeholder", "Paste your own host's encrypted Alma pairing link")
		g5Input(c.Key("ho-link"), p, &st.link, ph).Password().Label(ph)

		if st.canRemem {
			ui.Column(c).Gap(sgFieldY).Children(func() {
				if szHoCheckbox(c.Key("ho-remember"), p, T("remoteHandoff.remember", "Remember this host on this computer"), st.remember) {
					st.remember = !st.remember
				}
				if st.remember {
					lph := T("remoteHandoff.labelPlaceholder", "Name (optional), e.g. Office Mac")
					g5Input(c.Key("ho-label"), p, &st.label, lph).Label(lph)
					if t := hoTruncate(st.label, hoMaxLabel); t != st.label { // maxLength={60}
						st.label = t
					}
				}
			})
		}

		_, valid := hoParsePairing(st.link)
		icon, spin := (*ui.SVG)(nil), false
		if st.busy {
			icon, spin = hoLoaderCircle, true
		}
		ui.Row(c).Children(func() {
			if g5Button(c.Key("ho-connect"), p, g5Btn{v: g5Primary, sm: true, icon: icon, iconSize: 14, iconGap: 4.875, spin: spin, disabled: st.busy || !valid},
				T("remoteHandoff.connect", "Open project handoff")).Clicked() && !st.busy && valid {
				a.hoConnect(st, mr)
			}
		})
		errLine()
		xs(T("remoteHandoff.security", "The pairing link is a key to your host; never share it. The window uses a temporary isolated session: closing it clears this computer's cache, without stopping work on the host. A remembered host keeps only its pairing link, encrypted by the system keychain; remove it with ×. Local-machine actions are unavailable."), p.MutedForeground)
	})
}

// hoConnect is the Open project handoff click: open, then remember (only
// after the window opened, so a broken link is never saved) and reset.
func (a *App) hoConnect(st *hoState, mr *mobileRelayState) {
	st.busy, mr.err, mr.errHo = true, "", true
	link, label, remember := st.link, st.label, st.remember
	var pend *gd1Pending
	if remember {
		pend = a.gd1Expect(link, "", label) // openHandoff(link, label) titles the window
	}
	a.hoOpen(link, func(err error) {
		a.gd1Unexpect(link, pend)
		if err == nil && remember {
			var h hoHost
			if h, err = hoStoreFn().remember(link, label); err == nil {
				a.gd1Remembered(link, h.ID)
			}
		}
		st.busy = false
		if err != nil {
			mr.err = err.Error()
			return
		}
		st.link, st.label, st.remember = "", "", false
		if remember {
			a.hoRefresh(st)
		}
	})
}

// hoHostRow is one saved host: flex items-center gap-3 py-2 pr-2 pl-3,
// Monitor 15, label/relayHost truncating, the sm outline Open button (a
// spinner while opening) and the icon-xs ghost forget ×.
func (a *App) hoHostRow(c *ui.Context, p *theme.Palette, st *hoState, mr *mobileRelayState, h hoHost, divider bool) {
	T := i18n.T
	if divider { // divide-y
		ui.Box(c).Height(1).Background(p.Border)
	}
	ui.Row(c).AlignItems(ui.Center).Gap(sgListItemPad).Padding(sgIconX, sgIconX, sgIconX, sgListItemPad).Children(func() {
		ui.Icon(c, hoMonitor).Size(15, 15).TextColor(p.MutedForeground).Shrink(0)
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Children(func() {
			ui.Text(c, h.Label).FontSize(textSm).LineHeight(lhSm).TextColor(p.Foreground).TextAlign(ui.Start).MaxLines(1).Ellipsis("…")
			ui.Text(c, h.RelayHost).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).TextAlign(ui.Start).MaxLines(1).Ellipsis("…")
		})
		icon, spin := (*ui.SVG)(nil), false
		if st.openingID == h.ID {
			icon, spin = hoLoaderCircle, true
		}
		if g5Button(c.Key("open"), p, g5Btn{v: g5Outline, sm: true, icon: icon, iconSize: 14, iconGap: 4.875, spin: spin, disabled: st.openingID != ""},
			T("remoteHandoff.open", "Open")).Clicked() && st.openingID == "" {
			a.hoOpenSaved(st, mr, h.ID)
		}
		forget := T("remoteHandoff.forget", "Forget this host")
		// variant="ghost" (hover:bg-muted/50) size="icon-xs", which the
		// settings density draws as a circle; text-muted-foreground throughout.
		b := ui.ButtonBase(c.Key("forget")).Size(19.5, 19.5).Shrink(0).Radius(9.75).Justify(ui.Center).AlignItems(ui.Center).
			Label(forget)
		szTitleTip(c, p, b, forget) // title=: the system tooltip (sz_handoff.go)
		if b.Hovered() {
			b.Background(rowHover(p))
		}
		b.Transition(colorFade(hoverDuration)).Children(func() {
			ui.Icon(c, hoX).Size(14, 14).TextColor(p.MutedForeground)
		})
		if b.Clicked() {
			id := h.ID
			go func() {
				hdmForget(id)
				_ = hoStoreFn().forget(id)
				a.update(func() { a.hoRefresh(st) })
			}()
		}
	})
}

// hoOpenSaved is a saved host's Open: unseal its link (marking it opened)
// and open it; the list refreshes either way.
func (a *App) hoOpenSaved(st *hoState, mr *mobileRelayState, id string) {
	if w := a.gd1HostWindow(id); w != nil { // remote-handoff-saved-open: focus the open one
		gd1FocusWindow(w)
		return
	}
	st.openingID, mr.err, mr.errHo = id, "", true
	go func() {
		link, err := hoStoreFn().open(id)
		a.update(func() {
			done := func(err error) {
				st.openingID = ""
				if err != nil {
					mr.err = err.Error()
				}
				a.hoRefresh(st)
			}
			if err != nil {
				done(err)
				return
			}
			if a.rcOpenHost(id) { // rc_open.go: the native chat, not connected.html
				done(nil)
				return
			}
			a.gd1OpenHandoff(link, id, gd1LabelOf(gd1HostRefs(), id), done)
		})
	}()
}
