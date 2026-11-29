package app

// HerdrDialogs' AddComputerDialog (origin src/components/herdr/
// HerdrDialogs.tsx): add a computer from the pairing link its Alma shows
// in Settings › Mobile; and Computers, the popover that renames, forgets
// and opens remembered ones.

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
	// manageFrom is the chip Computers opened from: "hds" or "rc".
	manageFrom string
	// The computer being renamed, its name as edited, and whether its
	// field had the focus last frame.
	renaming    string
	renameText  string
	renameFocus bool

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
						ic.TransformOrigin(.5, .5).Rotate(spinDeg(ic, "spin", time.Second))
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

// hdmManage is Manage computers…: a popover under the computer chip that
// opened it ("hds", herdr's sidebar, or "rc", the Alma side), as narrow as
// a menu, a row per remembered computer: its name as text, how it is
// reached under it. A press on a row opens that computer; its context
// menu renames it in place or forgets it; the trash shows while the
// pointer is on the row. Forgetting asks first. Escape or a press outside
// closes it. This computer is not in it (it can't be forgotten), and with
// no other computer the chip's menu has no Manage item.
//
// It was a 480pt dialog with a description and a Close button, every
// name an always-there text field that read as a form (2026-11-30).
func (a *App) hdmManage(c *ui.Context, p *theme.Palette, anchor ui.Element, from string, hosts []herdr.Host, pick func(id string)) {
	m := &a.hds.hdm
	if m.manageFrom != from {
		return
	}
	var remote []herdr.Host
	for _, h := range hosts {
		if h.Remote {
			remote = append(remote, h)
		}
	}
	was := m.managing
	hdsPopover(c, p, anchor, &m.managing, &m.managePres, hdmManageW, false, func() {
		ui.Column(c.Key("hdm-manage")).FillWidth().Padding(4.75).Children(func() {
			ui.Text(c, i18n.T("herdr.manage.title", "Computers")).FillWidth().Padding(0, 8, 6, 8).FontSize(11.5).LineHeight(1.5).
				FontWeight(500).TextColor(p.MutedForeground).TextAlign(ui.Start)
			if len(remote) == 0 {
				ui.Text(c, i18n.T("herdr.manage.empty", "No other computers yet.")).FillWidth().Padding(6, 8, 10, 8).FontSize(textSm).
					LineHeight(lhSm).TextColor(p.MutedForeground).TextAlign(ui.Start)
			}
			for i := range remote {
				a.hdmComputerRow(c, p, remote[i], pick)
			}
		})
	})
	if was && m.forgetting {
		m.managing = true // a press on the Forget alert over it is not outside it
	}
	if !m.managing {
		m.renaming = ""
	}
}

// hdmManageW is the Computers popover's width: a name and its route.
const hdmManageW = 340

// hdmComputerRow is a computer in Computers: 44pt, the whole row a button
// that opens it, the name text until Rename… makes it a field (saved on
// Enter or blur, put back when empty).
func (a *App) hdmComputerRow(c *ui.Context, p *theme.Palette, h herdr.Host, pick func(id string)) {
	m := &a.hds.hdm
	editing := m.renaming == h.ID
	save := func(next string) {
		next = strings.TrimSpace(next)
		if next == "" || next == h.Label {
			return
		}
		id, reg := h.ID, a.hds.reg
		go func() {
			_ = hoStoreFn().hdmRename(id, next)
			if reg != nil {
				reg.Refresh()
			}
		}()
	}
	name := hdsHostName(&h)
	row := ui.ButtonBase(c.Key("row-"+h.ID)).FillWidth().Height(44).Padding(0, 4, 0, 8).Gap(10).Radius(radiusMd).AlignItems(ui.Center).
		Label(name)
	hover := row.Hovered() && !editing
	if hover {
		row.Background(p.Foreground.Alpha(0.06))
	}
	row.Transition(colorFade(hoverDuration))
	row.ContextMenu(func(mn *ui.Menu) {
		if mn.Item(i18n.T("herdr.manage.rename", "Rename…")).Chosen() {
			m.renaming, m.renameText, m.renameFocus = h.ID, h.Label, false
		}
		mn.Separator()
		if mn.Item(i18n.T("herdr.manage.forgetMenu", "Forget…")).Chosen() {
			m.forgetting, m.forgetHost = true, h
		}
	})
	row.Children(func() {
		ui.Icon(c, hdsIMonitor).Size(16, 16).Shrink(0).TextColor(p.MutedForeground)
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(1).Children(func() {
			if !editing {
				ui.Text(c, name).FontSize(13).LineHeight(16.0 / 13).TextColor(p.Foreground).TextAlign(ui.Start).
					MaxLines(1).Ellipsis("…")
			} else {
				in := ui.TextInputBase(c.Key("name-"+h.ID), &m.renameText).Height(18).Margin(-1, -4).Padding(0, 4).Radius(radiusSm).
					FontSize(13).TextColor(p.Foreground).Background(p.Muted).Border(1, p.Ring.Alpha(.5)).
					Label(i18n.T("herdr.manage.name", "Name")).FillWidth()
				focused := in.Focused()
				if !m.renameFocus && !focused {
					in.Focus()
				}
				if in.Submitted() || (m.renameFocus && !focused) {
					save(m.renameText)
					m.renaming = ""
				}
				m.renameFocus = focused
			}
			hdsRouteLine(c, p, &h)
		})
		// The trash, there while the pointer is on the row.
		forget := i18n.T("herdr.manage.forget", "Forget")
		b := g4Btn(c.Key("forget-"+h.ID), p, g4B{v: g4Ghost, sm: true, icon: hdsITrash2, iconSize: 13, px: 6, iconOnly: true, tip: forget})
		show := float32(0)
		if hover {
			show = 1
		}
		b.Opacity(fadeValue(b, "show", show, hoverDuration))
		if b.Clicked() && hover {
			m.forgetting, m.forgetHost = true, h
		}
	})
	if row.Clicked() && !editing && !m.forgetting && m.managing {
		m.managing = false
		pick(h.ID)
	}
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
