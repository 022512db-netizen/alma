package app

import (
	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// sbThreadProjectName is the project a thread belongs to, as the Projects
// sidebar groups it (a worktree under its parent project), for the
// Compact and GTD rows; "" for a thread outside any known project.
func (a *App) sbThreadProjectName(t *api.Thread) string {
	if t == nil || t.WorkspaceID == nil || *t.WorkspaceID == "" {
		return ""
	}
	ws := a.sbWorkspace(*t.WorkspaceID)
	for n := 0; n < 16 && ws != nil && ws.ParentWorkspaceID != nil; n++ {
		parent := a.sbWorkspace(*ws.ParentWorkspaceID)
		if parent == nil {
			break
		}
		ws = parent
	}
	if ws == nil {
		return ""
	}
	return sbWsName(ws)
}

// sbProjectTag is the project's name after a Compact/GTD row's title: the
// Projects sidebar's muted sub-line, small and truncated, so the title
// keeps the room. It reports whether the thread has a project.
func (a *App) sbProjectTag(c *ui.Context, p *theme.Palette, t *api.Thread) (ui.Element, bool) {
	name := a.sbThreadProjectName(t)
	if name == "" {
		return ui.Element{}, false
	}
	fg := p.MutedForeground.Alpha(0.6)
	return a.gwcRedact(ui.Text(c.Key("sbProjTag"), name).Shrink(0).MaxWidth(96).MaxLines(1).Ellipsis("…").
		FontSize(sbProjSubFs).LineHeight(1.429).FontWeight(500).TextColor(fg), fg, gwcBar), true
}
