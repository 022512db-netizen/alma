package app

// A herdr chat in a worktree of its own: in a workspace whose folder is a
// git repository, a new tab can open on a fresh branch checked out under
// ~/alma/worktrees/<repo>/<name>. The workspace remembers the choice and
// the branch it starts from; the computer's Alma keeps both and makes the
// worktree (electron/herdr/worktree.ts). The switch is in the New Tab
// menu and the ⌘N picker; the base branch in the workspace's Worktree…

import (
	"math"
	"strconv"
	"strings"
	"time"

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

// hdsCreatingPrefix starts the route id of a tab whose worktree is being
// made: no herdr pane is named so.
const hdsCreatingPrefix = "~wt-"

// hdsCreating is a new tab whose worktree its computer is making. Its page
// shows at once (hdsCreatingPage) and gives way to the tab's own once
// herdr names it; a failure stays on it, with a retry.
type hdsCreating struct {
	id, host string
	store    *herdr.Store
	ws       herdr.Workspace
	agent    herdr.AgentKind
	cwd      string
	busy     bool
	err      string
	// log is what the computer said it is doing, oldest first.
	log []hdsWtLine
}

// hdsWtLine is a step in the creating page's log; shown once it has
// played its entry.
type hdsWtLine struct {
	herdr.WorktreeStep
	shown bool
}

func hdsCreatingID() string {
	return hdsCreatingPrefix + strconv.FormatInt(time.Now().UnixNano(), 36)
}

// hdsCreate asks for cr's tab, in a worktree or not; once herdr names it,
// its page takes cr's place, if cr's is still the one shown.
func (a *App) hdsCreate(cr *hdsCreating, worktree bool) {
	s := &a.hds
	cr.busy, cr.err, cr.log = true, "", nil
	onStep := func(st herdr.WorktreeStep) {
		a.update(func() {
			if cr.busy && len(cr.log) < 12 {
				cr.log = append(cr.log, hdsWtLine{WorktreeStep: st})
			}
		})
	}
	if !worktree {
		onStep = nil
	}
	go func() {
		id, err := cr.store.NewAgentTabSteps(a.ctx, cr.ws, cr.cwd, cr.agent, worktree, onStep)
		a.update(func() {
			cr.busy = false
			mine := s.creating == cr
			here := mine && a.cvRoute() == herdr.PaneRoute(cr.host, cr.id)
			if err != nil {
				if here {
					cr.err = err.Error()
					return
				}
				if mine {
					s.creating = nil
				}
				a.pushToast(toastError, i18n.T("herdr.newTab.failed", "Couldn't open a new tab: {{error}}", "error", err.Error()), "")
				return
			}
			if mine {
				s.creating = nil
			}
			if id == "" {
				return
			}
			if cr.store.State().Snapshot.FindPane(id) == nil {
				cwd := cr.cwd
				if worktree {
					cwd = "" // the worktree's, as the snapshot will show
				}
				s.fresh, s.freshHost, s.freshUntil = herdr.Pane{ID: id, WorkspaceID: cr.ws.ID, Cwd: cwd, Agent: string(cr.agent), Scrollback: -1}, cr.host, time.Now().Add(hdsFreshFor)
				time.AfterFunc(hdsFreshFor, func() { a.update(func() {}) })
			}
			if here {
				a.hdsReplace(herdr.PaneRoute(cr.host, id))
				a.hdsFollowPane(cr.host, id)
				n3bRequestNewPaneFocus(id, time.Now())
			}
		})
	}()
}

// hdsCreatingPage is the new tab while its worktree is made: what is
// happening and a sweeping hairline; a failure, with what git said.
func (a *App) hdsCreatingPage(c *ui.Context, p *theme.Palette, sel hdsSel, cr *hdsCreating) {
	ui.Column(c.Key("hds-creating")).Grow(1).FillWidth().MinHeight(0).Padding(0, 19.5).Justify(ui.Center).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Width(320).Gap(6.5).Padding(32.5, 0).AlignItems(ui.Center).Children(func() {
			if cr.err == "" {
				ui.Icon(c, hdciGitBranch).Size(19.5, 19.5).TextColor(p.MutedForeground.Alpha(0.7))
				ui.Text(c, i18n.T("herdr.worktree.creating", "Creating worktree…")).FontSize(14).FontWeight(500).LineHeight(1.4).TextColor(p.Foreground).TextAlign(ui.Center)
				from := i18n.T("herdr.worktree.fromDefault", "From the default branch")
				if b := strings.TrimSpace(cr.ws.Worktree.Base); b != "" {
					from = i18n.T("herdr.worktree.fromBase", "From {{base}}", "base", b)
				}
				ui.Text(c, from).MaxWidth(320).FontSize(12.5).LineHeight(1.4).TextColor(p.MutedForeground).TextAlign(ui.Center).MaxLines(1).Ellipsis("…")
				hdsCreatingBar(c, p)
				hdsCreatingLog(c, p, cr)
				return
			}
			ui.Icon(c, apIAlertCircle).Size(19.5, 19.5).TextColor(p.Destructive)
			ui.Text(c, i18n.T("herdr.worktree.createFailed", "Couldn't create the worktree")).FontSize(14).FontWeight(500).LineHeight(1.4).TextColor(p.Foreground).TextAlign(ui.Center)
			ui.Text(c, cr.err).MaxWidth(320).FontSize(12.5).LineHeight(1.4).TextColor(p.MutedForeground).TextAlign(ui.Center).MaxLines(6).Ellipsis("…").Selectable()
			ui.Row(c).Margin(9.75, 0, 0, 0).Gap(8).Children(func() {
				if g4Btn(c, p, g4B{v: g4Outline, label: i18n.T("herdr.worktree.without", "Open without worktree"), disabled: cr.busy}).Clicked() && !cr.busy {
					a.hdsCreate(cr, false)
				}
				if g4Btn(c, p, g4B{v: g4Primary, label: i18n.T("herdr.worktree.retry", "Try again"), disabled: cr.busy}).Clicked() && !cr.busy {
					a.hdsCreate(cr, true)
				}
			})
		})
	})
}

// hdsWtLogRows is how many steps the log has room for: its height is held
// from the start, so the page above it never moves as lines come.
const hdsWtLogRows = 6

// hdsWtStepText is a step as the log says it.
func hdsWtStepText(st herdr.WorktreeStep) string {
	d := st.Detail
	switch st.Step {
	case "repo":
		return i18n.T("herdr.worktree.step.repo", "Checking repository {{name}}", "name", d)
	case "fetch":
		return i18n.T("herdr.worktree.step.fetch", "Pulling the latest from {{remote}}", "remote", d)
	case "base":
		return i18n.T("herdr.worktree.step.base", "Starting from {{ref}}", "ref", d)
	case "dir":
		return i18n.T("herdr.worktree.step.dir", "Creating folder {{path}}", "path", d)
	case "branch":
		return i18n.T("herdr.worktree.step.branch", "Checking out branch {{branch}}", "branch", d)
	case "open":
		return i18n.T("herdr.worktree.step.open", "Opening the tab")
	}
	return ""
}

// hdsWtLogW is the most the log is wide. Its lines start at its left
// edge, so the marks stand in a column.
const hdsWtLogW = float32(340)

// hdsWtLogWidth is how wide the log is: as its widest line so far, at
// most hdsWtLogW, so the block it makes sits centred under the bar
// rather than leaning left while the long lines are still to come.
func hdsWtLogWidth(c *ui.Context, log []hdsWtLine) float32 {
	w := float32(0)
	for _, ln := range log {
		text := hdsWtStepText(ln.WorktreeStep)
		if text == "" {
			continue
		}
		if tw, _ := c.MeasureText(0, ui.Span{Text: text, Size: 12}); tw > w {
			w = tw
		}
	}
	if w == 0 {
		return 0
	}
	return min(11+6.5+float32(math.Ceil(float64(w))), hdsWtLogW)
}

// hdsCreatingLog is what the computer says it is doing, a line a step
// under the bar: the steps done with a check, the one under way with a
// breathing dot. Each line rises into place as it comes; the newest stay
// when there are more than it has room for.
func hdsCreatingLog(c *ui.Context, p *theme.Palette, cr *hdsCreating) {
	const lh = float32(19.5)
	lines, off := cr.log, 0
	if len(lines) > hdsWtLogRows {
		off = len(lines) - hdsWtLogRows
		lines = lines[off:]
	}
	logCol := ui.Column(c.Key("hds-creating-log")).Margin(16.25, 0, 0, 0).Height(lh * hdsWtLogRows).AlignItems(ui.Start)
	if w := hdsWtLogWidth(c, cr.log); w > 0 {
		// The first line sets it at once; a longer one later widens it,
		// the block moving to stay centred.
		if !cr.log[0].shown {
			logCol.Jump("w", w)
		}
		logCol.Width(logCol.AnimateWith("w", w, 240*time.Millisecond, hdsWtMove))
	}
	logCol.Children(func() {
		for i := range lines {
			ln := &lines[i]
			text := hdsWtStepText(ln.WorktreeStep)
			if text == "" {
				continue
			}
			last := i == len(lines)-1
			row := ui.Row(c.Key(hdsWtLineKey(off + i))).Height(lh).MaxWidth(hdsWtLogW).Gap(6.5).AlignItems(ui.Center)
			if !ln.shown {
				row.Jump("in", 0)
				ln.shown = true
			}
			v := row.AnimateWith("in", 1, 220*time.Millisecond, hdsWtEase)
			row.Opacity(v).Translate(0, (1-v)*4)
			row.Children(func() {
				ui.Box(c.Key("mark")).Size(11, 11).Shrink(0).Justify(ui.Center).AlignItems(ui.Center).Children(func() {
					if last {
						dot := ui.Box(c.Key("dot")).Size(4, 4).Radius(2)
						t := dot.Loop("breathe", 1400*time.Millisecond, ui.Linear)
						a := float32(0.35 + 0.35*(1-math.Abs(float64(2*t-1))))
						dot.Background(p.Foreground.Alpha(a))
						return
					}
					ui.Icon(c, hdciCheck).Size(11, 11).TextColor(p.MutedForeground.Alpha(0.6))
				})
				col := p.MutedForeground.Alpha(0.6)
				if last {
					col = p.Foreground.Alpha(0.75)
				}
				ui.Text(c, text).Shrink(1).MinWidth(0).FontSize(12).LineHeight(lh / 12).TextColor(col).MaxLines(1).Ellipsis("…")
			})
		}
	})
}

// hdsWtLineKey keys a log line by its place in the whole log.
type hdsWtLineKey int

// hdsWtEase is the log lines' entry: a strong ease-out.
var hdsWtEase = ui.CubicBezier(.23, 1, .32, 1)

// hdsWtMove is the log widening on screen: a strong ease-in-out.
var hdsWtMove = ui.CubicBezier(.77, 0, .175, 1)

// hdsCreatingBar is a hairline with a third of it sweeping across, at a
// constant pace.
func hdsCreatingBar(c *ui.Context, p *theme.Palette) {
	const w, h = float32(160), float32(2)
	track := ui.Box(c.Key("hds-creating-bar")).Margin(11.375, 0, 0, 0).Width(w).Height(h).Radius(h / 2).Clip().Background(p.Foreground.Alpha(0.08))
	track.Children(func() {
		t := track.Loop("sweep", 1200*time.Millisecond, ui.Linear)
		bw := w / 3
		ui.Box(c).Absolute().Left(0).Top(0).Width(bw).Height(h).Radius(h/2).Background(p.Foreground.Alpha(0.5)).Translate(-bw+t*(w+bw), 0)
	})
}
