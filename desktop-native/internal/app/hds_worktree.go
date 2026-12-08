package app

// A herdr chat in a worktree of its own: in a workspace whose folder is a
// git repository, a new tab can open on a fresh branch checked out under
// ~/alma/worktrees/<repo>/<name>. The workspace remembers the choice and
// the branch it starts from; the computer's Alma keeps both and makes the
// worktree (electron/herdr/worktree.ts). The switch is in the New Tab
// menu and the ⌘N picker; the base branch in the workspace's Worktree…

import (
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// hdsWorktreeDlg is a workspace's Worktree dialog.
type hdsWorktreeDlg struct {
	open bool
	pres presence
	ws   herdr.Workspace
	on   bool
	base string
	busy bool
	err  string
}

// hdsWorktreeOn: new chats in ws open in a worktree.
func hdsWorktreeOn(ws herdr.Workspace) bool { return ws.GitRepo && ws.Worktree.On }

// hdsSetWorktree turns ws's worktree on or off; the switch moves at once.
func (a *App) hdsSetWorktree(st *herdr.Store, id string, on bool) {
	if st == nil {
		return
	}
	go func() {
		if _, err := st.SetWorktree(a.ctx, id, &on, nil); err != nil {
			a.update(func() {
				a.pushToast(toastError, i18n.T("herdr.worktree.failed", "Couldn't change the worktree setting: {{error}}", "error", err.Error()), "")
			})
		}
	}()
}

// hdsSmallSwitch is the switch drawn in a row that toggles it: it takes no
// clicks of its own.
func hdsSmallSwitch(c *ui.Context, p *theme.Palette, on bool) {
	b := ui.Row(c.Key("switch")).Size(28, 16).Shrink(0).PassThrough() // a row: the knob starts at the left
	mgSwitch(c, p, b, on, 16, 12)
}

// hdsWorktreeRow is the New Tab menu's switch for ws.
func (a *App) hdsWorktreeRow(c *ui.Context, p *theme.Palette, sel hdsSel, ws herdr.Workspace, open bool) {
	on := ws.Worktree.On
	label := i18n.T("herdr.worktree.toggle", "Worktree")
	b := ui.ButtonBase(c.Key("worktree")).FillWidth().Height(26).Radius(radiusSm).Padding(0, 6.5).Gap(6.5).AlignItems(ui.Center).Label(label)
	if b.Hovered() {
		b.Background(p.Muted)
	}
	b.Children(func() {
		ui.Icon(c, hdciGitBranch).Size(14, 14).Shrink(0).TextColor(p.Foreground.Alpha(0.7))
		ui.Text(c, label).Grow(1).Shrink(1).MinWidth(0).TextAlign(ui.Start).FontSize(textSm).LineHeight(lhSm).TextColor(p.Foreground).MaxLines(1).Ellipsis("…")
		hdsSmallSwitch(c, p, on)
	})
	if b.Clicked() && open {
		a.hdsSetWorktree(sel.Store, ws.ID, !on)
	}
}

// hdsOpenWorktree opens ws's Worktree dialog.
func (a *App) hdsOpenWorktree(ws herdr.Workspace) {
	d := &a.hds.worktree
	*d = hdsWorktreeDlg{open: true, pres: d.pres, ws: ws, on: ws.Worktree.On, base: ws.Worktree.Base}
}

func (a *App) hdsWorktreeDialog(c *ui.Context, p *theme.Palette, sel hdsSel) {
	d := &a.hds.worktree
	cancel := func() {
		if !d.busy {
			d.open = false
		}
	}
	save := func() {
		st := sel.Store
		if st == nil || d.busy {
			return
		}
		d.busy, d.err = true, ""
		id, on, base := d.ws.ID, d.on, d.base
		go func() {
			got, err := st.SetWorktree(a.ctx, id, &on, &base)
			a.update(func() {
				d.busy = false
				if err != nil {
					d.err = err.Error()
					return
				}
				d.on, d.base, d.open = got.On, got.Base, false
			})
		}()
	}
	msgDialog(c, p, "hds-worktree", &d.pres, d.open, cancel, 400, func() {
		g4DlgHeader(c, p, d.ws.Title(), "")
		ui.Column(c).Gap(11.375).Padding(6.5, 19.5).Children(func() {
			row := ui.ButtonBase(c.Key("on")).FillWidth().Gap(9.75).AlignItems(ui.Center).Label(i18n.T("herdr.worktree.on", "New chats get their own worktree"))
			row.Children(func() {
				ui.Icon(c, hdciGitBranch).Size(13, 13).Shrink(0).TextColor(p.MutedForeground)
				g4Text(c, i18n.T("herdr.worktree.on", "New chats get their own worktree"), textSm, lhSm*textSm, 0, p.Foreground).Grow(1).Shrink(1).MinWidth(0)
				hdsSmallSwitch(c, p, d.on)
			})
			if row.Clicked() {
				d.on = !d.on
			}
			ui.Column(c).Gap(4.875).Children(func() {
				g4Text(c, i18n.T("herdr.worktree.base", "Base branch"), textXs, 13, 500, p.Foreground)
				in := g3Input(c.Key("base"), p, &d.base, i18n.T("herdr.worktree.basePlaceholder", "Default branch"))
				in.Font(theme.FontMono).FontSize(textXs)
				if d.pres.entering {
					in.Focus()
				}
				if in.Submitted() {
					save()
				}
			})
			if d.err != "" {
				g4Xs(c, d.err, p.Destructive)
			}
		})
		g4DlgFooter(c, func() {
			if g4Btn(c, p, g4B{v: g4Outline, label: i18n.T("common.cancel", "Cancel")}).Clicked() {
				cancel()
			}
			if g4Btn(c, p, g4B{v: g4Primary, label: i18n.T("common.save", "Save"), disabled: d.busy, spin: d.busy}).Clicked() {
				save()
			}
		})
	})
}
