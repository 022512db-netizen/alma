package app

// ux42. T3Code filters its thread list from a project combobox: a search
// field over its projects, a click keeps to one, Shift+click adds or
// drops one and keeps the list open, and All projects clears it. Alma's
// scope (ux39) came only from a thread's menu, one project at a time.
// Now the sidebar footer carries the filter: an icon while every project
// shows, the project's name (or how many) once the list keeps to some.

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

var luListFilter = lucide(`<path d="M2 5h20"></path><path d="M6 12h12"></path><path d="M9 19h6"></path>`)

type ux42State struct {
	open, focused bool
	pres          presence
	q             string
	hi            int
}

var ux42 ux42State

// ux42Projects are the projects to pick from, as the sidebar orders them:
// no worktrees (they file under their project) and no temporary folders.
func (a *App) ux42Projects(q string) []*api.Workspace {
	q = strings.ToLower(strings.TrimSpace(q))
	var out []*api.Workspace
	for i := range a.sb.workspaces {
		ws := &a.sb.workspaces[i]
		if ws.IsWorktree || ws.IsTemporary {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(sbWsName(ws)), q) {
			continue
		}
		out = append(out, ws)
	}
	return out
}

// ux42Pick is a click on project id ("" for All projects): with Shift it
// adds or drops the project and the list stays open.
func (a *App) ux42Pick(id string, shift bool) {
	switch {
	case id == "":
		a.ux39SetAll(nil)
	case shift:
		sc := a.ux39Scopes()
		out := sc[:0:0]
		for _, s := range sc {
			if s != id {
				out = append(out, s)
			}
		}
		if len(out) == len(sc) {
			out = append(out, id)
		}
		a.ux39SetAll(out)
		return
	default:
		a.ux39SetAll([]string{id})
	}
	ux42.open = false
}

// ux42Label is the trigger's text: "" for all, else the project or how
// many.
func (a *App) ux42Label() string {
	sc := a.ux39Scopes()
	switch len(sc) {
	case 0:
		return ""
	case 1:
		name, _ := clipChars(sbWsName(a.sbWorkspace(sc[0])), 18)
		return name
	}
	return i18n.T("sidebar.contextMenu.projectsCount", "{{count}} projects", "count", fmt.Sprint(len(sc)))
}

// ux42Filter is the footer's trigger and its list.
func (a *App) ux42Filter(c *ui.Context, p *theme.Palette) {
	label := a.ux42Label()
	if label == "" && len(a.ux42Projects("")) < 2 && !ux42.open {
		return
	}
	title := i18n.T("sidebar.contextMenu.filterThreadsByProject", "Filter by project")
	ui.Box(c).Width(4.875).Shrink(0)
	b := ui.ButtonBase(c.Key("ux42-trigger")).Shrink(0).Gap(4.875).AlignItems(ui.Center).Label(title).Tooltip(title)
	if label != "" {
		a.sbmoPillLook(c, p, b, luFolderTree, label)
	} else {
		fg := p.MutedForeground.Alpha(0.8)
		if b.Hovered() || ux42.open {
			fg = p.Foreground
			b.Background(p.Foreground.Alpha(0.08))
		}
		b.Size(22.75, 22.75).Radius(999).Justify(ui.Center).Transition(colorFade(hoverDuration)).Children(func() {
			ui.Icon(c, luListFilter).Size(12, 12).TextColor(fg)
		})
	}
	if b.Clicked() {
		ux42.open = !ux42.open
		if ux42.open {
			ux42.q, ux42.hi, ux42.focused = "", 0, false
		}
	}
	a.ux42Popover(c, p, b)
}

func (a *App) ux42Popover(c *ui.Context, p *theme.Palette, trig ui.Element) {
	st := &ux42
	open := st.open
	shown := st.pres.shown(open)
	if !shown {
		return
	}
	list := a.ux42Projects(st.q)
	ids := make([]string, 0, len(list)+1)
	if strings.TrimSpace(st.q) == "" {
		ids = append(ids, "")
	}
	for _, ws := range list {
		ids = append(ids, ws.ID)
	}
	st.hi = min(max(st.hi, 0), max(len(ids)-1, 0))
	all := len(a.ux39Scopes()) == 0
	ui.PopoverBase(c, trig, &shown, func(panel ui.Element) {
		panel.Margin(0, 0, 4, 0)
		panel.Width(234).Radius(radiusMd).Clip().Background(p.Popover).Border(1, p.Border).
			Shadow(0, 4, 6, -1, ui.RGBA(0, 0, 0, 0.1)).Shadow(0, 2, 4, -2, ui.RGBA(0, 0, 0, 0.1))
		st.pres.radix(panel, open, 0, slide, 0, 1)
		panel.Children(func() {
			ui.Row(c).Padding(0, 9.75).AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(p.Border).Children(func() {
				ui.Icon(c, luSearch).Size(13, 13).Shrink(0).TextColor(p.Foreground).Opacity(0.5)
				ph := i18n.T("workspace.searchProjects", "Search projects...")
				in := ui.TextInputBase(c.Key("ux42-search"), &st.q).PlainSelection().Placeholder(ph).Label(ph).
					PlaceholderColor(p.MutedForeground).TextColor(p.Foreground).FontSize(textSm).LineHeight(lhSm).
					Grow(1).Height(32.5).Padding(0, 6.5).Background(ui.Transparent).BorderWidth(0)
				if !st.focused {
					in.Focus()
					st.focused = true
				}
				in.OnTextKey(func(k ui.TextKey) bool {
					if k.Mods&^ui.Shift != 0 || k.Mods == ui.Shift && k.Key != ui.KeyEnter {
						return false
					}
					switch k.Key {
					case ui.KeyDown:
						st.hi = min(st.hi+1, len(ids)-1)
					case ui.KeyUp:
						st.hi = max(st.hi-1, 0)
					case ui.KeyEnter:
						if st.hi < len(ids) {
							a.ux42Pick(ids[st.hi], k.Mods == ui.Shift)
						}
					case ui.KeyEscape:
						st.open = false
					default:
						return false
					}
					return true
				})
			})
			if len(ids) == 0 {
				ui.Text(c, i18n.T("workspace.searchNoResults", "No matching projects")).Padding(19.5, 0).TextAlign(ui.Center).
					FontSize(textSm).LineHeight(lhSm).TextColor(p.MutedForeground)
				return
			}
			ui.Scroll(c.Key("ux42-list")).MaxHeight(300).Padding(3.25).Children(func() {
				for i, id := range ids {
					name, on, icon := i18n.T("sidebar.contextMenu.allProjects", "All projects"), all, luListFilter
					if id != "" {
						name, on, icon = sbWsName(a.sbWorkspace(id)), a.ux39In(id), luFolder
					}
					it := ui.ButtonBase(c.Key("ux42-"+id)).Padding(4.875, 6.5).Gap(6.5).Radius(radiusSm).AlignItems(ui.Center).Label(name)
					if i == st.hi {
						it.Background(p.Muted)
					}
					if it.Hovered() && st.hi != i {
						st.hi = i
					}
					it.Children(func() {
						ui.Icon(c, icon).Size(13, 13).Shrink(0).TextColor(p.MutedForeground)
						ui.Text(c, name).FontSize(textSm).LineHeight(lhSm).TextColor(p.Foreground).MaxLines(1).Ellipsis("…").Grow(1).Shrink(1).TextAlign(ui.Start)
						op := float32(0)
						if on {
							op = 1
						}
						ui.Icon(c, luCheck).Size(13, 13).Shrink(0).TextColor(p.Foreground).Opacity(op)
					})
					if it.Clicked() && open {
						a.ux42Pick(id, it.ClickModifiers()&ui.Shift != 0)
					}
				}
			})
		})
	})
	if open && !shown {
		st.open = false
	}
}
