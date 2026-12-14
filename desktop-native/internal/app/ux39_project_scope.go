package app

// ux39/ux40. T3Code scopes its thread list to a project: the thread menu has
// "Filter by <project>" (and "Show all projects" while it filters), and
// the list shows only that project's threads. Alma listed every thread of
// every project at once. Now:
//
//   - the thread menu has Filter by <project> for a thread in a project,
//     Show all projects while one is chosen;
//   - every list mode keeps to the project (a worktree's threads count as
//     its project's); the open thread always stays listed, so a new chat
//     does not vanish from under the cursor;
//   - the footer shows the project as a pill; a click shows all again;
//   - New Chat starts in the project while the list keeps to it;
//   - the choice is remembered across launches, and a project that is
//     gone filters nothing.

import (
	"context"
	"errors"
	"math"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

const ux39Key = "alma:project-scope"

var (
	ux39Scope  string
	ux39Loaded bool
)

// ux39Root is the project a workspace files under: a worktree's parent.
func (a *App) ux39Root(id string) string {
	if ws := a.sbWorkspace(id); ws != nil && ws.IsWorktree && ws.ParentWorkspaceID != nil && *ws.ParentWorkspaceID != "" {
		return *ws.ParentWorkspaceID
	}
	return id
}

// ux39Scopes are the projects the list keeps to, none for all: stored
// comma-joined, and a project that is gone drops out.
func (a *App) ux39Scopes() []string {
	if sc, ok := a.ux72Scopes(); ok { // ux72_spaces.go: a workspace's projects
		return sc
	}
	scope, _ := a.nwScopeGet() // nw_window.go: each window has its own
	var out []string
	for _, id := range strings.Split(scope, ",") {
		if id != "" && (id == sbUncat || a.sbWorkspace(id) != nil) {
			out = append(out, id)
		}
	}
	return out
}

// ux39ScopeKey is the scope as one string, "" for all.
func (a *App) ux39ScopeKey() string { return strings.Join(a.ux39Scopes(), ",") }

// ux39Active is the one project the list keeps to, "" for all or for
// several (a new chat then picks no project for itself).
func (a *App) ux39Active() string {
	if sc := a.ux39Scopes(); len(sc) == 1 && sc[0] != ux72None && sc[0] != sbUncat {
		return sc[0]
	}
	return ""
}

// ux39In reports whether project id is in the scope.
func (a *App) ux39In(id string) bool {
	for _, s := range a.ux39Scopes() {
		if s == id {
			return true
		}
	}
	return false
}

// ux39Out reports whether the scope (ux39ScopeKey) leaves t out of the list.
// A one-off project filter keeps the open thread in sight; a workspace
// (ux72) does not: switching to workspace B left the open chat's project
// from workspace A listed in B, as if it belonged there (Discord: Sloan).
func (a *App) ux39Out(t *api.Thread, scope string) bool {
	if scope == "" || t.ID == a.current && a.ux72Cur() == nil {
		return false
	}
	id := sbUncat // no project, or one that is gone: Uncategorized (sbProjBuild)
	if t.WorkspaceID != nil && *t.WorkspaceID != "" && a.sbWorkspace(*t.WorkspaceID) != nil {
		id = a.ux39Root(*t.WorkspaceID)
	}
	return !strings.Contains(","+scope+",", ","+id+",")
}

// ux39Set scopes the list to a project, "" for all.
func (a *App) ux39Set(id string) {
	if id == "" {
		a.ux39SetAll(nil)
		return
	}
	a.ux39SetAll([]string{id})
}

// ux39SetAll scopes the list to projects, none for all.
func (a *App) ux39SetAll(ids []string) {
	a.nwScopeSet(strings.Join(ids, ","), "") // a one-off filter steps out of the workspace
	a.sbTouch()
	if a.win != nil {
		a.win.Invalidate()
	}
}

// ux39MenuLabel is the thread menu's item for t: whether to show it, and
// its label.
func (a *App) ux39MenuLabel(t *api.Thread) (string, bool) {
	if t.WorkspaceID == nil || *t.WorkspaceID == "" {
		if a.ux39ScopeKey() != "" {
			return i18n.T("sidebar.contextMenu.showAllProjects", "Show all projects"), true
		}
		return "", false
	}
	root := a.ux39Root(*t.WorkspaceID)
	ws := a.sbWorkspace(root)
	if ws == nil {
		return "", false
	}
	if a.ux39In(root) {
		return i18n.T("sidebar.contextMenu.showAllProjects", "Show all projects"), true
	}
	return i18n.T("sidebar.contextMenu.filterByProject", "Filter by {{name}}", "name", ux40Short(sbWsName(ws))), true
}

// ux39MenuLabelFit is ux39MenuLabel with the project name trimmed if needed so
// the localized "Filter by {{name}}" label fits on one line within ux40MenuMax.
func (a *App) ux39MenuLabelFit(c *ui.Context, t *api.Thread) (string, bool) {
	if t.WorkspaceID == nil || *t.WorkspaceID == "" {
		if a.ux39ScopeKey() != "" {
			return i18n.T("sidebar.contextMenu.showAllProjects", "Show all projects"), true
		}
		return "", false
	}
	root := a.ux39Root(*t.WorkspaceID)
	ws := a.sbWorkspace(root)
	if ws == nil {
		return "", false
	}
	if a.ux39In(root) {
		return i18n.T("sidebar.contextMenu.showAllProjects", "Show all projects"), true
	}
	return ux40FitLabel(c, sbWsName(ws), func(name string) string {
		return i18n.T("sidebar.contextMenu.filterByProject", "Filter by {{name}}", "name", name)
	}, ux40MenuMax), true
}

// ux39Toggle is the menu item's click for t.
func (a *App) ux39Toggle(t *api.Thread) {
	if t.WorkspaceID == nil || a.ux39In(a.ux39Root(*t.WorkspaceID)) {
		a.ux39Set("")
		return
	}
	a.ux39Set(a.ux39Root(*t.WorkspaceID))
}

// ux40NewLabel is the thread menu's "New thread on <branch>" (T3Code's
// new-thread-on-branch) for a thread in a worktree, "New thread in
// <project>" for one in a project: a new thread where t works.
func (a *App) ux40NewLabel(t *api.Thread) (string, bool) {
	if t.WorkspaceID == nil || *t.WorkspaceID == "" {
		return "", false
	}
	ws := a.sbWorkspace(*t.WorkspaceID)
	if ws == nil {
		return "", false
	}
	if ws.IsWorktree && ws.WorktreeBranch != nil && *ws.WorktreeBranch != "" {
		return i18n.T("sidebar.contextMenu.newThreadOnBranch", "New chat on {{branch}}", "branch", ux40Short(*ws.WorktreeBranch)), true
	}
	return i18n.T("sidebar.contextMenu.newThreadInProject", "New chat in {{name}}", "name", ux40Short(sbWsName(ws))), true
}

// ux40NewLabelFit is ux40NewLabel with the project/branch name trimmed if
// needed so the localized label (including trailing verbs like "中新建对话")
// fits on one line within ux40MenuMax (Discord: WuSix).
func (a *App) ux40NewLabelFit(c *ui.Context, t *api.Thread) (string, bool) {
	if t.WorkspaceID == nil || *t.WorkspaceID == "" {
		return "", false
	}
	ws := a.sbWorkspace(*t.WorkspaceID)
	if ws == nil {
		return "", false
	}
	if ws.IsWorktree && ws.WorktreeBranch != nil && *ws.WorktreeBranch != "" {
		return ux40FitLabel(c, *ws.WorktreeBranch, func(branch string) string {
			return i18n.T("sidebar.contextMenu.newThreadOnBranch", "New chat on {{branch}}", "branch", branch)
		}, ux40MenuMax), true
	}
	return ux40FitLabel(c, sbWsName(ws), func(name string) string {
		return i18n.T("sidebar.contextMenu.newThreadInProject", "New chat in {{name}}", "name", name)
	}, ux40MenuMax), true
}

// ux40NameMax is the most characters of a project or branch name the
// "New thread in" item shows; a longer one ends in "…".
const ux40NameMax = 24

// ux40Short is name cut to ux40NameMax characters.
func ux40Short(name string) string {
	r := []rune(name)
	if len(r) <= ux40NameMax {
		return name
	}
	return strings.TrimSpace(string(r[:ux40NameMax-1])) + "…"
}

// ux40MenuMax is the widest the thread menu grows for its "New thread in"
// item.
const ux40MenuMax = 320

// sbMenuChromeX is the horizontal chrome of a menuPanel row with an optional
// leading icon and trailing accessory.
func sbMenuChromeX(iconW, trailingW float32) float32 {
	chrome := float32(2*menuPanelPad + 2*menuPanelBorder + 2*sbMenuItemPadX)
	if iconW > 0 {
		chrome += iconW + sbMenuItemGap
	}
	if trailingW > 0 {
		chrome += sbMenuItemGap + trailingW
	}
	return chrome
}

// ux40FitLabel formats labelFn(name) so it fits within maxW (including
// menuPanel + sbMenuItem chrome and slack), shortening name with "…" when
// full-width CJK runes exceed maxW even after ux40Short.
func ux40FitLabel(c *ui.Context, raw string, labelFn func(string) string, maxW float32) string {
	short := ux40Short(raw)
	lbl := labelFn(short)
	if c == nil {
		return lbl
	}
	maxTextW := maxW - sbMenuChromeX(sbMenuItemIcon, 0) - sbMenuWidthSlack
	if maxTextW <= 0 {
		return lbl
	}
	if lw, _ := c.MeasureText(0, ui.Span{Text: lbl, Size: textSm}); lw <= maxTextW {
		return lbl
	}
	r := []rune(short)
	if len(r) > 0 && r[len(r)-1] == '…' {
		r = r[:len(r)-1]
	}
	lo, hi := 1, len(r)-1
	best := ""
	for lo <= hi {
		mid := (lo + hi) / 2
		trimmed := strings.TrimSpace(string(r[:mid]))
		if trimmed == "" {
			lo = mid + 1
			continue
		}
		cand := labelFn(trimmed + "…")
		if lw, _ := c.MeasureText(0, ui.Span{Text: cand, Size: textSm}); lw <= maxTextW {
			best = cand
			lo = mid + 1
		} else {
			hi = mid - 1
		}
	}
	if best != "" {
		return best
	}
	return lbl
}

// sbMenuWidthFor grows menu width w (up to maxW when > 0) so a sbMenuItemSized
// row with iconW and trailingW fits label on one line without wrapping.
func sbMenuWidthFor(c *ui.Context, w float32, label string, iconW, trailingW, maxW float32) float32 {
	lw, _ := c.MeasureText(0, ui.Span{Text: label, Size: textSm})
	need := float32(math.Ceil(float64(lw + sbMenuChromeX(iconW, trailingW) + sbMenuWidthSlack)))
	if maxW > 0 {
		need = min(need, maxW)
	}
	return max(w, need)
}

// ux40MenuWidth is the thread menu's width w, grown so the "New thread in
// <project>" item fits on one line: a long project name wrapped it.
func ux40MenuWidth(c *ui.Context, w float32, label string) float32 {
	return sbMenuWidthFor(c, w, label, sbMenuItemIcon, 0, ux40MenuMax)
}

// ---- ux41: Turn into project ----
//
// T3Code turns a thread started from scratch into a project. In Alma a
// chat that worked without a project ran in a hidden temporary folder,
// and what it built there stayed out of reach of the Projects list. The
// thread menu's Turn into project keeps that folder as a project, named
// after the thread.

var luFolderPlus = lucide(`<path d="M12 10v6"></path><path d="M9 13h6"></path><path d="M20 20a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2h-7.9a2 2 0 0 1-1.69-.9L9.6 3.9A2 2 0 0 0 7.93 3H4a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2Z"></path>`)

var ux41Busy = map[string]bool{}

// ux41Offer reports whether t works in a temporary folder: the sidebar
// lists every project but the hidden temporary ones.
func (a *App) ux41Offer(t *api.Thread) bool {
	if t.WorkspaceID == nil || *t.WorkspaceID == "" || a.sb.workspaces == nil || ux41Busy[*t.WorkspaceID] {
		return false
	}
	ws := a.sbWorkspace(*t.WorkspaceID)
	return ws == nil || ws.IsTemporary && !ws.IsWorktree
}

// ux41Name is the new project's name: the thread's title, kept short.
func ux41Name(t *api.Thread) string {
	name, _ := clipChars(strings.TrimSpace(sbTitle(t)), 40)
	if name == "" {
		name = "Project"
	}
	return name
}

// ux41Turn makes t's own folder a project. The server keeps the same
// workspace row (POST /api/workspaces/:id/make-project): a per-chat session
// workspace (isSession, the folder every new chat gets) or a hidden
// temporary one becomes listed, so the thread and its id stay as they are.
// The old check knew only temporary folders and turned a session workspace
// away as "already has a project" (Discord: jym).
//
// It asks where the project lives first: the picker opens on the chat's
// folder, so choosing it keeps everything where it is, and choosing another
// moves the folder's files there with it (Discord: Lifesign: the project
// stayed in the day folder, its outputs left behind).
func (a *App) ux41Turn(t *api.Thread) {
	if !a.ux41Offer(t) || a.client == nil {
		return
	}
	id, name := *t.WorkspaceID, ux41Name(t)
	ux41Busy[id] = true
	cl, ctx := a.client, a.ctx
	go func() {
		from := ""
		if ws, err := cl.CVWorkspace(ctx, id); err == nil {
			from = ws.Path
		}
		a.update(func() {
			ux41Pick(a, from, func(path string) {
				go a.ux41TurnAt(id, name, from, path)
			}, func() { delete(ux41Busy, id) })
		})
	}()
}

// ux41Pick asks for the project's folder, starting at from (a test stubs it).
var ux41Pick = func(a *App, from string, done func(string), cancel func()) {
	a.rcPickDirAt(from, i18n.T("sidebar.contextMenu.turnIntoProject", "Turn into project"), done, cancel)
}

// ux41TurnAt makes workspace id a project at path, off the UI thread: in
// place when path is its own folder, else moved there (mvAdopt).
func (a *App) ux41TurnAt(id, name, from, path string) {
	if path != "" && from != "" && filepath.Clean(path) == filepath.Clean(from) {
		path = ""
	}
	if path != "" && a.mvAdopt(id, path) {
		a.update(func() { delete(ux41Busy, id) })
		return
	}
	_, err := ux41Make(a.ctx, a.client, id, name, "")
	a.update(func() {
		delete(ux41Busy, id)
		if err != nil {
			a.showError(err.Error())
			return
		}
		a.ux41Made(id, false)
		a.showSuccess(i18n.T("sidebar.contextMenu.projectCreated", "Project created"), name)
	})
}

// ux41Make is MakeProject, its 409 in the user's language. A server from
// before make-project (a computer on an older Alma) gets the same change
// through the generic update: the session flag cleared with the others.
func ux41Make(ctx context.Context, cl *api.Client, id, name, path string) (*api.MadeProject, error) {
	out, err := cl.MakeProject(ctx, id, name, path)
	var ae *api.Error
	if errors.As(err, &ae) {
		switch {
		case ae.Status == 409 && path == "":
			return nil, errors.New(i18n.T("sidebar.contextMenu.notTemporary", "This chat already has a project."))
		case ae.Status == 404 && ae.Message != "Workspace not found" && path == "":
			ws, gerr := cl.CVWorkspace(ctx, id)
			if gerr != nil {
				return nil, gerr
			}
			if !ws.IsTemporary && !ws.IsSession || ws.IsWorktree {
				return nil, errors.New(i18n.T("sidebar.contextMenu.notTemporary", "This chat already has a project."))
			}
			if err := cl.WSUpdateWorkspace(ctx, id, map[string]any{"isSession": false, "isTemporary": false, "showInList": true, "name": name}); err != nil {
				return nil, err
			}
			return &api.MadeProject{}, nil
		}
	}
	return out, err
}

// ux41Made refreshes what shows workspace id once it became a project:
// the header's name, the sidebar's projects, and, when its folder moved,
// the side panel showing that folder.
func (a *App) ux41Made(id string, moved bool) {
	delete(a.cv.ws, id) // the header names the project anew
	a.sbFetchWorkspaces()
	if s := a.artS(); moved && s.wsID == id && s.threadID != "" {
		a.artWorkspaceLeft()
		s.wsID, s.wsPath, s.wsRemoteHostID = "", "", ""
		a.artBind(s.threadID)
	}
}

// ---- ux44: Project card from the thread menu ----
//
// T3Code's thread menu opens the thread's project settings. Alma's project
// card (brief, focus, run config) opened only from the project row's hover
// button, out of reach in the flat list modes. The thread menu now opens
// the card of the project the thread files under.

// ux44Project is the project whose card t's menu opens, "" for none.
func (a *App) ux44Project(t *api.Thread) string {
	if t.WorkspaceID == nil || *t.WorkspaceID == "" {
		return ""
	}
	id := a.ux39Root(*t.WorkspaceID)
	if ws := a.sbWorkspace(id); ws == nil || ws.IsTemporary {
		return ""
	}
	return id
}
