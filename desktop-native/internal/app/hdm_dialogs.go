package app

// HerdrDialogs' AddComputerDialog and ManageComputersDialog (origin
// src/components/herdr/HerdrDialogs.tsx): add a computer from the pairing
// link its Alma shows in Settings › Mobile; rename and forget remembered
// ones.

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// hdmState is the two dialogs' state.
type hdmState struct {
	adding           bool
	addPres          presence
	addLink, addName string
	addBusy          bool
	addErr           string

	managing   bool
	managePres presence
	// The rows' edited names, and the host label each was last reset to.
	names, namesFrom map[string]string
	nameFocus        map[string]bool

	forgetting bool
	forgetHost herdr.Host
	forgetPres presence
}

// hdmOpenAdd opens Add computer, emptied (the dialog's open effect).
func (a *App) hdmOpenAdd() {
	m := &a.hds.hdm
	m.adding = true
	m.addLink, m.addName, m.addErr, m.addBusy = "", "", "", false
}

func (a *App) hdmDialogs(c *ui.Context, p *theme.Palette, sel hdsSel) {
	a.hdmAddDialog(c, p)
	a.hdmManageDialog(c, p, sel)
	a.hdmForgetDialog(c, p)
}

// hdmAddDialog is AddComputerDialog (max-w-[460px]).
func (a *App) hdmAddDialog(c *ui.Context, p *theme.Palette) {
	m := &a.hds.hdm
	cancel := func() {
		if !m.addBusy {
			m.adding = false
		}
	}
	add := func() {
		link := strings.TrimSpace(m.addLink)
		if link == "" || m.addBusy {
			return
		}
		m.addBusy, m.addErr = true, ""
		name := strings.TrimSpace(m.addName)
		reg := a.hds.reg
		go func() {
			h, err := hdmAdd(a.ctx, link, name)
			if err == nil && reg != nil {
				reg.Refresh()
			}
			a.update(func() {
				m.addBusy = false
				if err != nil {
					m.addErr = err.Error()
					return
				}
				m.adding = false
				if a.rc.forChat { // added from the Alma side: its chat shows (rc_host.go)
					a.rc.forChat = false
					a.rcSelect(h.ID)
					return
				}
				if reg != nil {
					reg.Select(h.ID)
				}
				a.navigate("/agents")
			})
		}()
	}
	label := func(t string) {
		g4Text(c, t, textXs, 13, 500, p.Foreground)
	}
	msgDialog(c, p, "hdm-add", &m.addPres, m.adding, cancel, 460, func() {
		g4DlgHeader(c, p, i18n.T("herdr.add.title", "Add a computer"),
			i18n.T("herdr.add.description", "Paste the pairing link from Settings › Mobile in Alma on that computer."))
		ui.Column(c).Gap(11.375).Padding(6.5, 19.5).Children(func() {
			ui.Column(c).Gap(4.875).Children(func() {
				label(i18n.T("herdr.add.link", "Pairing link"))
				in := g3Input(c.Key("link"), p, &m.addLink, "alma://connect?…")
				in.Font(theme.FontMono).FontSize(textXs)
				if m.addPres.entering {
					in.Focus()
				}
				if in.Submitted() {
					add()
				}
			})
			ui.Column(c).Gap(4.875).Children(func() {
				ui.Row(c).Gap(3.25).Children(func() {
					label(i18n.T("herdr.add.name", "Name"))
					g4Text(c, "· "+i18n.T("herdr.add.optional", "optional"), textXs, 13, 0, p.MutedForeground)
				})
				if in := g3Input(c.Key("name"), p, &m.addName, "studio-mac"); in.Submitted() {
					add()
				}
			})
			if m.addBusy || m.addErr != "" {
				fg := p.MutedForeground
				text := i18n.T("herdr.add.checking", "Checking the link…")
				if m.addErr != "" {
					fg, text = p.Destructive, m.addErr
				}
				ui.Row(c).Gap(6.5).AlignItems(ui.Center).Children(func() {
					if m.addBusy {
						ic := ui.Icon(c, hdsILoader2).Size(11.375, 11.375).TextColor(fg).Shrink(0)
						ic.TransformOrigin(.5, .5).Rotate(ic.Loop("spin", time.Second, ui.Linear) * 360)
					}
					g4Xs(c, text, fg).Grow(1).Shrink(1).MinWidth(0).TextAlign(ui.Start)
				})
			}
		})
		g4DlgFooter(c, func() {
			if g4Btn(c, p, g4B{v: g4Outline, label: i18n.T("common.cancel", "Cancel"), disabled: m.addBusy}).Clicked() {
				cancel()
			}
			if g4Btn(c, p, g4B{v: g4Primary, label: i18n.T("herdr.add.add", "Add"), disabled: m.addBusy || strings.TrimSpace(m.addLink) == ""}).Clicked() {
				add()
			}
		})
	})
}

// hdmManageDialog is ManageComputersDialog (max-w-[480px]).
func (a *App) hdmManageDialog(c *ui.Context, p *theme.Palette, sel hdsSel) {
	m := &a.hds.hdm
	var remote []herdr.Host
	for _, h := range sel.Hosts.Hosts {
		if h.Remote {
			remote = append(remote, h)
		}
	}
	closeIt := func() { m.managing = false }
	msgDialog(c, p, "hdm-manage", &m.managePres, m.managing, closeIt, 480, func() {
		g4DlgHeader(c, p, i18n.T("herdr.manage.title", "Computers"),
			i18n.T("herdr.manage.description", "Computers whose agents you can drive from here."))
		ui.Column(c).Gap(3.25).Padding(6.5, 19.5).Children(func() {
			if len(remote) == 0 {
				ui.Text(c, i18n.T("herdr.manage.empty", "No other computers yet.")).FillWidth().Padding(13, 0).FontSize(textSm).
					LineHeight(lhSm).TextColor(p.MutedForeground).TextAlign(ui.Center)
			}
			for i := range remote {
				a.hdmComputerRow(c, p, remote[i])
			}
		})
		g4DlgFooter(c, func() {
			if g4Btn(c, p, g4B{v: g4Outline, label: i18n.T("common.close", "Close")}).Clicked() {
				closeIt()
			}
		})
	})
}

// hdmComputerRow is ComputerRow: the name edits in place (saved on blur
// or Enter, put back when empty), the route under it, and Forget.
func (a *App) hdmComputerRow(c *ui.Context, p *theme.Palette, h herdr.Host) {
	m := &a.hds.hdm
	if m.names == nil {
		m.names, m.namesFrom, m.nameFocus = map[string]string{}, map[string]string{}, map[string]bool{}
	}
	if from, ok := m.namesFrom[h.ID]; !ok || from != h.Label {
		m.names[h.ID], m.namesFrom[h.ID] = h.Label, h.Label
	}
	save := func() {
		next := strings.TrimSpace(m.names[h.ID])
		if next == "" || next == h.Label {
			m.names[h.ID] = h.Label
			return
		}
		id, reg := h.ID, a.hds.reg
		go func() {
			err := hoStoreFn().hdmRename(id, next)
			if reg != nil {
				reg.Refresh()
			}
			if err != nil {
				a.update(func() { m.names[id] = m.namesFrom[id] })
			}
		}()
	}
	ui.Row(c.Key("row-"+h.ID)).Gap(8.125).Padding(4.875, 3.25).Radius(radiusMd).AlignItems(ui.Center).Children(func() {
		ui.Icon(c, hdsIMonitor).Size(13, 13).Shrink(0).TextColor(p.MutedForeground)
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(1.625).Children(func() {
			name := m.names[h.ID]
			in := ui.TextInputBase(c.Key("name-"+h.ID), &name).Height(19.5).Padding(0, 3.25).Radius(radiusSm).
				FontSize(textSm).TextColor(p.Foreground).Label(i18n.T("herdr.manage.name", "Name")).FillWidth()
			m.names[h.ID] = name
			focused := in.Focused()
			switch {
			case focused:
				in.Background(p.Muted.Alpha(0.6))
			case in.Hovered():
				in.Background(p.Muted.Alpha(0.4))
			}
			if in.Submitted() || (m.nameFocus[h.ID] && !focused) {
				save()
			}
			m.nameFocus[h.ID] = focused
			ui.Box(c).Padding(0, 3.25).Children(func() { hdsRouteLine(c, p, &h) })
		})
		forget := i18n.T("herdr.manage.forget", "Forget")
		if g4Btn(c.Key("forget-"+h.ID), p, g4B{v: g4Ghost, sm: true, icon: hdsITrash2, iconSize: 11.375, px: 4.9, iconOnly: true, tip: forget}).Clicked() {
			m.forgetting, m.forgetHost = true, h
		}
	})
}

// hdmForgetDialog is the Forget AlertDialog over Manage computers.
func (a *App) hdmForgetDialog(c *ui.Context, p *theme.Palette) {
	m := &a.hds.hdm
	h := m.forgetHost
	cancel := func() { m.forgetting = false }
	g3AlertDialog(c, p, "hdm-forget", &m.forgetPres, m.forgetting, cancel,
		i18n.T("herdr.manage.forgetTitle", "Forget {{name}}?", "name", h.Label),
		i18n.T("herdr.manage.forgetDescription", "You'll need its pairing link to add it again."), func() {
			if g3AlertButton(c.Key("cancel"), p, false, i18n.T("common.cancel", "Cancel")).Clicked() && m.forgetting {
				cancel()
			}
			if g3AlertButton(c.Key("ok"), p, true, i18n.T("herdr.manage.forget", "Forget")).Clicked() && m.forgetting {
				m.forgetting = false
				id, reg := h.ID, a.hds.reg
				go func() {
					hdmForget(id)
					_ = hoStoreFn().forget(id)
					if reg != nil {
						reg.Refresh()
					}
				}()
			}
		})
}
