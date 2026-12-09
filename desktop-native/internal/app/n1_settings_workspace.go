package app

import (
	"runtime"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// e4daf3ae: WorkspaceSettings restyled. Both cards are Card gap-4 p-6;
// projects and hosts are one bordered divide-y list of quiet rows whose
// actions only show on row hover; empty/loading states are a dashed row;
// the add-host field sits under the hosts list. Actions and loading are
// settings_workspace.go's.

const (
	n1WsGap     = sgStackY      // Card gap-4
	n1WsTagSize = 11.0          // text-[11px]
	n1WsIconSm  = 26.0          // Button size="icon-sm" (size-8)
	n1WsIconXs  = 19.5          // Button size="icon-xs" (size-6)
	n1WsRowPadY = sgFieldY      // py-2.5
	n1WsRowPadX = sgListItemPad // px-3
)

type n1WsActKey struct{}

// n1WsProjectsCard is the Projects card.
func (a *App) n1WsProjectsCard(c *ui.Context, p *theme.Palette, st *wsState) {
	T := i18n.T
	defaultID := a.sw.str("general.defaultWorkspaceId")
	sCard(c, p, func() {
		ui.Row(c).Justify(ui.SpaceBetween).AlignItems(ui.Start).Gap(sgStackY).Children(func() {
			ui.Column(c).Shrink(1).MinWidth(0).Children(func() {
				sH3(c, p, T("workspace.title", "Projects"), 0)
				ui.Text(c, T("workspace.listDescription", "")).FontSize(textSm).LineHeight(lhSm).
					TextColor(p.MutedForeground).Margin(sgTight, 0, 0, 0)
			})
			ui.Row(c).Gap(sgInlineX).AlignItems(ui.Center).Shrink(0).Children(func() {
				if wsButton(c, p, btnOutlineSm, siWsServer, sgIconX, T("workspace.remote.selectRemoteFolder", "Remote Folder..."), 26, false, false).Clicked() {
					a.wsOpenPicker(st)
				}
				if wsButton(c, p, btnPrimary, siWsPlus, sgIconX, T("workspace.addWorkspace", "Add Project"), 26, false, false).Clicked() {
					a.wsAddWorkspace(st)
				}
			})
		})

		all := a.wsAutoWorktreeAll()
		ui.Row(c).Gap(sgIconX).AlignItems(ui.Center).Tooltip(T("workspace.autoWorktreeAllDescription", "New chats in every Git project start in their own worktree")).Children(func() {
			ui.Icon(c, siWsGitBranch).Size(12, 12).Shrink(0).TextColor(p.MutedForeground)
			ui.Text(c, T("workspace.autoWorktreeAll", "Auto Worktree for all projects")).Grow(1).TextAlign(ui.Start).FontSize(textSm).LineHeight(lhSm)
			if sSwitch(c, p, T("workspace.autoWorktreeAll", "Auto Worktree for all projects"), all) {
				a.wsSaveGeneral("autoWorktreeAll", !all)
			}
		})
		clean := a.wsAutoCleanupWorktrees()
		ui.Row(c).Gap(sgIconX).AlignItems(ui.Center).Tooltip(T("workspace.autoCleanupWorktreesDescription", "When every chat in a worktree is archived or deleted, remove its folder. The branch stays; a worktree with uncommitted changes is kept")).Children(func() {
			ui.Icon(c, siWsGitBranch).Size(12, 12).Shrink(0).TextColor(p.MutedForeground)
			ui.Text(c, T("workspace.autoCleanupWorktrees", "Clean up finished worktrees")).Grow(1).TextAlign(ui.Start).FontSize(textSm).LineHeight(lhSm)
			if sSwitch(c, p, T("workspace.autoCleanupWorktrees", "Clean up finished worktrees"), clean) {
				a.wsSaveGeneral("autoCleanupWorktrees", !clean)
			}
		})

		if st.deleteErr != "" {
			n1WsErrorBox(c, p, st)
		}

		switch list := a.wsVisible(st); {
		case st.loading && len(list) == 0:
			n1WsDashedRow(c, p, func(row ui.Element) {
				row.Gap(sgIconX)
				g2Spinner(c, row, 14, p.MutedForeground)
				ui.Text(c, T("common.loading", "Loading...")).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground)
			})
		case len(list) == 0:
			n1WsDashedRow(c, p, func(ui.Element) {
				ui.Icon(c, siWsFolder).Size(16, 16).Shrink(0).TextColor(p.MutedForeground.Alpha(0.7))
				ui.Text(c, T("workspace.noWorkspaces", "No projects yet")).Grow(1).TextAlign(ui.Start).
					FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground)
			})
		default:
			n1WsList(c, p, func() {
				for i := range list {
					if i > 0 {
						sgRuleLine(c, p)
					}
					a.n1WsRow(c.Key("n1ws-"+list[i].ID), p, st, list[i], defaultID)
				}
			})
		}

		// label: Switch + "Show temporary", self-start; the text toggles too.
		ui.Row(c).AlignSelf(ui.Start).Gap(sgIconX).AlignItems(ui.Center).Children(func() {
			label := T("workspace.showTemporary", "Show temporary")
			toggled := sSwitch(c.Key("n1ws-showtemp"), p, label, st.showTemp)
			t := ui.ButtonBase(c.Key("n1ws-showtemp-l")).Label(label).Children(func() {
				ui.Text(c, label).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground)
			})
			if toggled || t.Clicked() {
				st.showTemp = !st.showTemp
				a.wsLoadWorkspaces(st)
			}
		})
	}).Gap(n1WsGap)
}

// n1WsDashedRow is the empty/loading row: rounded-md border-dashed px-3
// py-2.5, gap-3.
func n1WsDashedRow(c *ui.Context, p *theme.Palette, fn func(row ui.Element)) {
	row := ui.Row(c).AlignItems(ui.Center).Gap(sgListItemPad).Padding(n1WsRowPadY, n1WsRowPadX).Radius(sgRadius).
		Border(sgRule, p.Border).BorderStyle(ui.BorderDashed)
	row.Children(func() { fn(row) })
}

// n1WsList is divide-y divide-border overflow-hidden rounded-md border.
func n1WsList(c *ui.Context, p *theme.Palette, fn func()) {
	ui.Column(c).Radius(sgRadius).Border(sgRule, p.Border).Clip().Children(fn)
}

// n1WsRowBase is a list row: group flex items-center gap-3 px-3 py-2.5
// transition-colors hover:bg-muted/50. It returns the row and how far the
// row's hover-only actions are shown (group-hover / group-focus-within
// opacity, transition-opacity 150ms).
func n1WsRowBase(c *ui.Context, p *theme.Palette, keep bool) (ui.Element, float32) {
	row := ui.Row(c).AlignItems(ui.Center).Gap(sgListItemPad).Padding(n1WsRowPadY, n1WsRowPadX)
	hov := row.Hovered()
	bg := ui.Transparent
	if hov {
		bg = p.Muted.Alpha(0.5)
	}
	row.Background(bg).Transition(colorFade(hoverDuration))
	v := float32(0)
	if hov || keep {
		v = 1
	}
	return row, fadeValue(row, n1WsActKey{}, v, hoverDuration)
}

// n1WsTag is span rounded px-1.5 py-px text-[11px] with an optional
// size-10 icon (gap-1).
func n1WsTag(c *ui.Context, icon *ui.SVG, label string, fg, bg ui.Color) {
	ui.Row(c).Padding(sgRule, sgIconX).Radius(sgTagRadius).Background(bg).Gap(sgTight).AlignItems(ui.Center).Shrink(0).Children(func() {
		if icon != nil {
			ui.Icon(c, icon).Size(10, 10).TextColor(fg)
		}
		ui.Text(c, label).FontSize(n1WsTagSize).LineHeight(czDenLH()).TextColor(fg).MaxLines(1)
	})
}

// n1WsIconBtn is Button size="icon-sm" variant="ghost" with a 14px icon:
// fg, hoverFg on hover (zero keeps fg), at opacity op (0..1).
func n1WsIconBtn(c *ui.Context, p *theme.Palette, icon *ui.SVG, label string, fg, hoverFg ui.Color, size float32, op float32) ui.Element {
	b := ui.ButtonBase(c).Size(size, size).Shrink(0).Radius(swCardRadius).Justify(ui.Center).AlignItems(ui.Center).Label(label).Tooltip(label)
	bg := ui.Transparent
	if b.Hovered() {
		bg = hoverFill(p)
		if hoverFg != (ui.Color{}) {
			fg = hoverFg
		}
	}
	b.Background(bg).Transition(colorFade(hoverDuration))
	if op < 1 {
		b.Opacity(op)
	}
	fg = fadeColor(b, fgKey{}, fg, hoverDuration)
	return b.Children(func() { ui.Icon(c, icon).Size(14, 14).TextColor(fg) })
}

// n1WsErrorBox is the deleteError alert: rounded-md border-destructive/40
// bg-destructive/10 px-3 py-2, AlertCircle 14, the icon-xs ghost X.
func n1WsErrorBox(c *ui.Context, p *theme.Palette, st *wsState) {
	ui.Row(c).Padding(sgIconX, sgListItemPad).Radius(sgRadius).Border(sgRule, p.Destructive.Alpha(0.4)).Background(p.Destructive.Alpha(0.1)).
		Gap(sgIconX).AlignItems(ui.Start).Children(func() {
		ui.Icon(c, siWsCircleAlert).Size(14, 14).Shrink(0).TextColor(p.Destructive).Margin(sgTextY, 0, 0, 0)
		ui.Text(c, st.deleteErr).Grow(1).TextAlign(ui.Start).FontSize(textSm).LineHeight(lhSm).TextColor(p.Destructive)
		if n1WsIconBtn(c, p, siWsX, i18n.T("common.close", "Close"), p.Destructive, ui.Color{}, n1WsIconXs, 1).Clicked() {
			st.deleteErr = ""
		}
	})
}

func (a *App) n1WsRow(c *ui.Context, p *theme.Palette, st *wsState, w api.WSWorkspace, defaultID string) {
	T := i18n.T
	isGit := st.git[w.ID]
	isDefault := defaultID != "" && defaultID == w.ID
	editing := st.editingID == w.ID
	remote := w.RemoteHostID != nil && *w.RemoteHostID != ""
	focused := st.branchFocused[w.ID]
	row, op := n1WsRowBase(c, p, focused)
	row.Children(func() {
		icon := siWsFolder
		if remote {
			icon = siWsServer
		}
		ui.Icon(c, icon).Size(16, 16).Shrink(0).TextColor(p.MutedForeground)
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Children(func() {
			if editing {
				ui.Row(c).Gap(sgTight).AlignItems(ui.Center).Children(func() {
					in := g2Input(c.Key("n1ws-rename"), p, &st.editingName, "", 0).Height(22.75).Grow(1).AutoFocus()
					if in.Submitted() {
						a.wsSaveEdit(st, w.ID)
					} else if in.Focused() && c.Shortcut(0, ui.KeyEscape) {
						st.editingID, st.editingName = "", ""
					}
					if n1WsIconBtn(c, p, siWsCheck, T("common.save", "Save"), p.Foreground, ui.Color{}, n1WsIconSm, 1).Clicked() {
						a.wsSaveEdit(st, w.ID)
					}
					if n1WsIconBtn(c, p, siWsX, T("common.cancel", "Cancel"), p.Foreground, ui.Color{}, n1WsIconSm, 1).Clicked() {
						st.editingID, st.editingName = "", ""
					}
				})
				return
			}
			ui.Row(c).Gap(sgIconX).AlignItems(ui.Center).MinWidth(0).Children(func() {
				ui.Text(c, w.Name).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(p.Foreground).
					MaxLines(1).Ellipsis("…").Shrink(1).MinWidth(0)
				if isDefault {
					n1WsTag(c, siWsStarFilled, T("workspace.isDefault", "Default"), p.Primary, p.Primary.Alpha(0.1))
				}
				if w.IsTemporary {
					n1WsTag(c, nil, T("workspace.temporary", "Temp"), p.MutedForeground, p.Muted)
				}
				if w.IsWorktree && w.WorktreeBranch != nil && *w.WorktreeBranch != "" {
					n1WsTag(c, siWsGitBranch, *w.WorktreeBranch, p.MutedForeground, p.Muted)
				}
			})
			path := w.Path
			if remote {
				name := "remote"
				for _, h := range st.hosts {
					if h.ID == *w.RemoteHostID {
						name = h.Name
					}
				}
				path = name + ":" + w.Path
			}
			ui.Text(c, path).Font(theme.FontMono).FontSize(n1WsTagSize).LineHeight(czDenLH()).
				TextColor(p.MutedForeground).MaxLines(1).Ellipsis("…").Tooltip(w.Path)
		})
		if editing {
			return
		}
		ui.Row(c).Gap(sgListItemPad).AlignItems(ui.Center).Shrink(0).Children(func() {
			if isGit && !w.IsWorktree {
				ui.Row(c).Gap(sgIconX).AlignItems(ui.Center).Children(func() {
					ui.Row(c).Gap(sgIconX).AlignItems(ui.Center).Tooltip(T("workspace.autoWorktreeDescription", "")).Children(func() {
						ui.Icon(c, siWsGitBranch).Size(12, 12).Shrink(0).TextColor(p.MutedForeground)
						ui.Text(c, T("workspace.autoWorktree", "Auto Worktree")).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground)
						if all := a.wsAutoWorktreeAll(); sSwitch(c, p, T("workspace.autoWorktree", "Auto Worktree"), w.AutoWorktree || all) && !all {
							on := !w.AutoWorktree
							a.wsPatch(st, w.ID, map[string]any{"autoWorktree": on},
								func(x *api.WSWorkspace) { x.AutoWorktree = on },
								func(x *api.WSWorkspace) { x.AutoWorktree = !on })
						}
					})
					if w.AutoWorktree || a.wsAutoWorktreeAll() {
						a.n1WsBranchInput(c, p, st, w)
					}
				})
			}
			if w.IsTemporary {
				ui.Row(c).Gap(sgIconX).AlignItems(ui.Center).Children(func() {
					ui.Text(c, T("workspace.showInList", "Show in list")).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground)
					if sSwitch(c, p, T("workspace.showInList", "Show in list"), w.ShowInList) {
						on := !w.ShowInList
						a.wsPatch(st, w.ID, map[string]any{"showInList": on},
							func(x *api.WSWorkspace) { x.ShowInList = on },
							func(x *api.WSWorkspace) { x.ShowInList = !on })
					}
				})
			}
			ui.Row(c).Gap(sgTextY).AlignItems(ui.Center).Children(func() {
				starTitle := T("workspace.setAsDefault", "Set as Default")
				starFg, starHover, starIcon := p.MutedForeground, p.Primary, siWsStar
				if isDefault {
					starTitle, starFg, starIcon = T("workspace.clearDefault", "Clear Default"), p.Primary, siWsStarFilled
				}
				if n1WsIconBtn(c, p, starIcon, starTitle, starFg, starHover, n1WsIconSm, op).Clicked() {
					if isDefault {
						a.wsSetDefault("")
					} else {
						a.wsSetDefault(w.ID)
					}
				}
				if !remote {
					title := T("workspace.openInExplorer", "Open in File Explorer")
					if runtime.GOOS == "darwin" {
						title = T("workspace.openInFinder", "Open in Finder")
					}
					if n1WsIconBtn(c, p, siWsFolderOpen, title, p.MutedForeground, ui.Color{}, n1WsIconSm, op).Clicked() {
						openExternal("file://" + w.Path)
					}
				}
				if n1WsIconBtn(c, p, siWsPin, T("workspace.pins.buttonTitle", "Pinned references"), p.MutedForeground, ui.Color{}, n1WsIconSm, op).Clicked() {
					a.wsOpenPins(st, w)
				}
				if n1WsIconBtn(c, p, siWsPencil, T("common.edit", "Edit"), p.MutedForeground, ui.Color{}, n1WsIconSm, op).Clicked() {
					st.editingID, st.editingName = w.ID, w.Name
				}
				if n1WsIconBtn(c, p, siWsTrash2, T("common.delete", "Delete"), p.MutedForeground, p.Destructive, n1WsIconSm, op).Clicked() {
					a.wsDeleteWorkspace(st, w.ID)
				}
			})
		})
	})
}

// n1WsBranchInput is the base-branch Input, now h-7 w-28 font-mono
// text-xs; it saves on blur or Enter like wsBranchInput.
func (a *App) n1WsBranchInput(c *ui.Context, p *theme.Palette, st *wsState, w api.WSWorkspace) {
	if st.branch == nil {
		st.branch, st.branchFocused = map[string]*string{}, map[string]bool{}
	}
	v := st.branch[w.ID]
	if v == nil {
		s := ""
		if w.AutoWorktreeBaseBranch != nil {
			s = *w.AutoWorktreeBaseBranch
		}
		v = &s
		st.branch[w.ID] = v
	}
	in := ui.TextInputBase(c.Key("n1ws-branch-"+w.ID), v).Placeholder(i18n.T("workspace.autoWorktreeBaseBranch", "Base Branch")).
		PlaceholderColor(p.MutedForeground.Alpha(0.6)).TextColor(p.Foreground).Font(theme.FontMono).FontSize(textXs).LineHeight(lhXs).
		Size(91, 22.75).Padding(0, sgInputPadX).Radius(radiusMd).Border(sgRule, p.Input).
		Tooltip(i18n.T("workspace.autoWorktreeBaseBranchDescription", `Optional. e.g. "develop" or "feat/abc", a branch only on this computer, or "HEAD" for the project's current checkout. If left empty, the remote default branch will be used.`))
	if p.Dark {
		in.Background(p.Input.Alpha(0.3))
	}
	focused := in.Focused()
	g2FocusRing(in, p, focused)
	was := st.branchFocused[w.ID]
	st.branchFocused[w.ID] = focused
	if in.Submitted() || (was && !focused) {
		val := strings.TrimSpace(*v)
		cur := ""
		if w.AutoWorktreeBaseBranch != nil {
			cur = *w.AutoWorktreeBaseBranch
		}
		if val != cur {
			var next any
			var ptr *string
			if val != "" {
				next, ptr = val, &val
			}
			prev := w.AutoWorktreeBaseBranch
			a.wsPatch(st, w.ID, map[string]any{"autoWorktreeBaseBranch": next},
				func(x *api.WSWorkspace) { x.AutoWorktreeBaseBranch = ptr },
				func(x *api.WSWorkspace) { x.AutoWorktreeBaseBranch = prev })
		}
	}
}

// n1WsHostsCard is the Remote Hosts card: title, the list (or a dashed
// empty row), then the user@host field and Connect.
func (a *App) n1WsHostsCard(c *ui.Context, p *theme.Palette, st *wsState) {
	T := i18n.T
	sCard(c, p, func() {
		ui.Column(c).Children(func() {
			sH3(c, p, T("workspace.remote.hostsTitle", "Remote Hosts"), 0)
			ui.Text(c, T("workspace.remote.hostsDescription", "")).FontSize(textSm).LineHeight(lhSm).
				TextColor(p.MutedForeground).Margin(sgTight, 0, 0, 0)
		})
		if len(st.hosts) == 0 {
			n1WsDashedRow(c, p, func(ui.Element) {
				ui.Icon(c, siWsServer).Size(16, 16).Shrink(0).TextColor(p.MutedForeground.Alpha(0.7))
				ui.Text(c, T("workspace.remote.noHosts", "")).Grow(1).TextAlign(ui.Start).
					FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground)
			})
		} else {
			n1WsList(c, p, func() {
				for i, h := range st.hosts {
					if i > 0 {
						sgRuleLine(c, p)
					}
					a.n1WsHostRow(c.Key("n1host-"+h.ID), p, st, h)
				}
			})
		}
		ui.Column(c).Children(func() {
			ui.Row(c).Gap(sgIconX).AlignItems(ui.Center).Children(func() {
				in := g2Input(c.Key("n1ws-new-host"), p, &st.newHost, "user@host", 0).Font(theme.FontMono).Height(swControlH).
					Grow(1).Shrink(1).MaxWidth(260) // p3: h-8 max-w-xs, inflated by the density CSS to 29.25
				if in.Submitted() {
					a.wsAddHost(st)
				}
				dis := strings.TrimSpace(st.newHost) == "" || st.addingHost
				if wsButton(c, p, btnOutlineSm, siWsPlus, sgIconX, T("workspace.remote.connect", "Connect"), 26, dis, st.addingHost).Clicked() {
					a.wsAddHost(st)
				}
			})
			if st.addHostErr != "" {
				ui.Text(c, st.addHostErr).FontSize(textXs).LineHeight(lhXs).TextColor(p.Destructive).Margin(sgHintY, 0, 0, 0)
			}
		})
	}).Gap(n1WsGap)
}

func (a *App) n1WsHostRow(c *ui.Context, p *theme.Palette, st *wsState, h api.WSRemoteHost) {
	T := i18n.T
	res := st.tests[h.ID]
	status := "unknown"
	if res != nil {
		status = "error"
		if res.OK {
			status = "connected"
		}
	} else if h.Status != nil && h.Status.State != "" {
		status = h.Status.State
	}
	row, op := n1WsRowBase(c, p, false)
	row.Children(func() {
		dot, title := p.MutedForeground.Alpha(0.4), T("workspace.remote.notChecked", "Not checked")
		switch status {
		case "connected":
			dot, title = ui.Hex("#7ba791"), T("workspace.remote.connected", "Connected")
		case "error":
			dot, title = p.Destructive, T("workspace.remote.connectionFailed", "Connection failed")
		}
		ui.Box(c).Size(sgDotSm, sgDotSm).Radius(sgDotSm / 2).Shrink(0).Background(dot).Tooltip(title)
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Children(func() {
			ui.Row(c).Gap(sgIconX).AlignItems(ui.Center).MinWidth(0).Children(func() {
				ui.Text(c, h.Name).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(p.Foreground).
					MaxLines(1).Ellipsis("…").Shrink(1).MinWidth(0)
				if h.Source == "ssh_config" {
					n1WsTag(c, nil, "ssh config", p.MutedForeground, p.Muted)
				}
				if h.WorkspaceCount > 0 {
					ui.Text(c, T("workspace.remote.projectCount", "{{count}} project(s)", "count", h.WorkspaceCount)).
						FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).Shrink(0)
				}
			})
			line := h.SSHTarget
			switch {
			case res != nil && res.OK && res.LatencyMs != nil:
				line += " · " + strconv.Itoa(*res.LatencyMs) + "ms"
			case res != nil && !res.OK && res.Error != "":
				line += " · " + res.Error
			case res == nil && h.Status != nil && h.Status.State == "error" && h.Status.Error != "":
				line += " · " + h.Status.Error
			}
			ui.Text(c, line).Font(theme.FontMono).FontSize(n1WsTagSize).LineHeight(czDenLH()).
				TextColor(p.MutedForeground).MaxLines(1).Ellipsis("…")
		})
		ui.Row(c).Gap(sgTight).AlignItems(ui.Center).Shrink(0).Children(func() {
			testing := st.testingID == h.ID
			label := T("workspace.remote.test", "Test")
			if testing {
				label = T("workspace.remote.testing", "Testing...")
			}
			if wsButton(c, p, btnOutlineSm, nil, sgIconX, label, 26, testing, testing).Clicked() {
				a.wsTestHost(st, h.ID)
			}
			if n1WsIconBtn(c, p, siWsTrash2, T("common.delete", "Delete"), p.MutedForeground, p.Destructive, n1WsIconSm, op).Clicked() {
				a.wsDeleteHost(st, h.ID)
			}
		})
	})
}
