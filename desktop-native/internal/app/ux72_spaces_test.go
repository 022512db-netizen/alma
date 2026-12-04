package app

import (
	"path/filepath"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

func TestUx72Spaces(t *testing.T) {
	old := cvLocalPath
	dir := t.TempDir()
	cvLocalPath = func() string { return filepath.Join(dir, "ls.json") }
	t.Cleanup(func() {
		cvLocalPath = old
		ux39Scope, ux39Loaded = "", false
		ux72Active, ux72Loaded = "", false
		ux42 = ux42State{}
	})
	ux39Scope, ux39Loaded = "", true
	ux72Active, ux72Loaded = "", true

	sp := func(s string) *string { return &s }
	a := &App{unread: map[string]bool{}, states: map[string]*threadState{}, generating: map[string]bool{}, settingsTree: map[string]any{}}
	a.sb.workspaces = []api.Workspace{
		{ID: "p", Name: "Proj"},
		{ID: "wt", Name: "proj-wt", IsWorktree: true, ParentWorkspaceID: sp("p")},
		{ID: "q", Name: "Other"},
		{ID: "r", Name: "Third"},
	}
	a.threads = []api.Thread{
		{ID: "a", Title: "A", WorkspaceID: sp("p")},
		{ID: "b", Title: "B", WorkspaceID: sp("wt")},
		{ID: "c", Title: "C", WorkspaceID: sp("q")},
		{ID: "d", Title: "D", WorkspaceID: sp("r")},
		{ID: "e", Title: "E"},
	}
	ids := func() (out []string) {
		for _, i := range a.sbVisible() {
			out = append(out, a.threads[i].ID)
		}
		return
	}
	a.ux39Set("r") // a one-off filter first
	work := a.ux72Create("  Work ")
	if work == "" || a.ux72Cur() == nil || a.ux72Cur().Name != "Work" || ux39Scope != "" {
		t.Fatalf("create: %q %+v scope %q", work, a.ux72Cur(), ux39Scope)
	}
	if got := ids(); len(got) != 0 { // an empty workspace keeps to nothing
		t.Fatalf("empty workspace lists %v", got)
	}
	if a.ux39Active() != "" || a.ux42Label() != "Work" {
		t.Fatalf("active %q label %q", a.ux39Active(), a.ux42Label())
	}
	ux42.open = true
	a.ux42Pick("p", false) // checks the project into the workspace, stays open
	if !ux42.open || a.ux72SpaceOf("p") != work {
		t.Fatalf("toggle in: open %v space %q", ux42.open, a.ux72SpaceOf("p"))
	}
	if got := ids(); len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Fatalf("work lists %v", got)
	}
	if a.ux39Active() != "p" {
		t.Fatalf("new chat project %q", a.ux39Active())
	}
	home := a.ux72Create("Home")
	a.ux72Move("p", home) // one workspace at most
	a.ux72Move("q", home)
	if a.ux72SpaceOf("p") != home || len(a.ux72Spaces()[0].Projects) != 0 {
		t.Fatalf("move: %+v", a.ux72Spaces())
	}
	if got := ids(); len(got) != 3 {
		t.Fatalf("home lists %v", got)
	}
	a.ux72Rename(home, "House")
	if a.ux42Label() != "House" {
		t.Fatalf("rename: %q", a.ux42Label())
	}
	ux72Loaded = false // the pick is remembered
	if a.ux72Cur() == nil || a.ux72Cur().ID != home {
		t.Fatal("pick not remembered")
	}
	a.ux42Pick("space:"+work, false)
	if ux42.open || a.ux72Cur().ID != work {
		t.Fatal("pick workspace")
	}
	a.ux72Joined("r") // a project added while Work is in view joins it
	if a.ux72SpaceOf("r") != work {
		t.Fatal("joined")
	}
	a.ux42Pick("", false) // All
	if a.ux72Cur() != nil || len(ids()) != 5 {
		t.Fatalf("all: %v", ids())
	}
	a.ux42Pick("space:"+home, false)
	a.ux72Delete(home)
	if a.ux72Cur() != nil || len(a.ux72Spaces()) != 1 || len(ids()) != 5 {
		t.Fatalf("delete: %+v %v", a.ux72Spaces(), ids())
	}
	a.ux42Pick("space:"+work, false)
	a.ux42Pick("q", true) // no workspace: a one-off filter leaves it
	a.ux39Set("q")
	if a.ux72Cur() != nil || a.ux39Active() != "q" {
		t.Fatal("one-off filter kept the workspace")
	}
	ux42.editing, ux42.edit = "+new", "Side"
	a.ux42Commit()
	if a.ux72Cur() == nil || a.ux72Cur().Name != "Side" || ux42.editing != "" {
		t.Fatal("commit new")
	}
}

// TestUx72SwitchDropsOpenProject: the open chat's project stays in its own
// workspace when another one is picked (Discord: Sloan, 0.4.956).
func TestUx72SwitchDropsOpenProject(t *testing.T) {
	old := cvLocalPath
	dir := t.TempDir()
	cvLocalPath = func() string { return filepath.Join(dir, "ls.json") }
	t.Cleanup(func() {
		cvLocalPath = old
		ux39Scope, ux39Loaded = "", false
		ux72Active, ux72Loaded = "", false
		ux42 = ux42State{}
	})
	ux39Scope, ux39Loaded = "", true
	ux72Active, ux72Loaded = "", true

	sp := func(s string) *string { return &s }
	a := &App{unread: map[string]bool{}, states: map[string]*threadState{}, generating: map[string]bool{}, settingsTree: map[string]any{}}
	a.sb.workspaces = []api.Workspace{{ID: "p", Name: "Proj"}, {ID: "q", Name: "Other"}}
	a.threads = []api.Thread{
		{ID: "a", Title: "A", WorkspaceID: sp("p")},
		{ID: "c", Title: "C", WorkspaceID: sp("q")},
	}
	wa := a.ux72Create("A")
	a.ux72Move("p", wa)
	wb := a.ux72Create("B")
	a.ux72Move("q", wb)
	a.ux72Select(wa)
	a.current = "a" // a chat of Proj is open
	a.sbProjBuild()
	a.ux72Select(wb)
	var got []string
	for _, i := range a.sbVisible() {
		got = append(got, a.threads[i].ID)
	}
	if len(got) != 1 || got[0] != "c" {
		t.Fatalf("workspace B lists %v, want [c]", got)
	}
	a.sbProjBuild()
	for _, g := range a.sb.proj.groups {
		if g.id == "p" {
			t.Fatalf("workspace B shows project p: %+v", a.sb.proj.groups)
		}
	}
	// A one-off project filter still keeps the open chat in sight.
	a.ux39Set("q")
	got = got[:0]
	for _, i := range a.sbVisible() {
		got = append(got, a.threads[i].ID)
	}
	if len(got) != 2 {
		t.Fatalf("one-off filter lists %v, want the open chat too", got)
	}
}

// Uncategorized files into a workspace like a project (Discord: Lifesign,
// 工作区无法绑定未分类): its chats show there, and a new chat in it takes
// no project.
func TestUx72Uncategorized(t *testing.T) {
	old := cvLocalPath
	dir := t.TempDir()
	cvLocalPath = func() string { return filepath.Join(dir, "ls.json") }
	t.Cleanup(func() {
		cvLocalPath = old
		ux39Scope, ux39Loaded = "", false
		ux72Active, ux72Loaded = "", false
		ux42 = ux42State{}
	})
	ux39Scope, ux39Loaded = "", true
	ux72Active, ux72Loaded = "", true

	sp := func(s string) *string { return &s }
	a := &App{unread: map[string]bool{}, states: map[string]*threadState{}, generating: map[string]bool{}, settingsTree: map[string]any{}}
	a.sb.workspaces = []api.Workspace{{ID: "p", Name: "Proj"}}
	a.threads = []api.Thread{
		{ID: "a", Title: "A", WorkspaceID: sp("p")},
		{ID: "e", Title: "E"},
		{ID: "g", Title: "G", WorkspaceID: sp("gone")},
	}
	ids := func() (out []string) {
		for _, i := range a.sbVisible() {
			out = append(out, a.threads[i].ID)
		}
		return
	}
	work := a.ux72Create("Work")
	items := a.ux42Items("")
	if items[len(items)-1] != sbUncat {
		t.Fatalf("picker items %v lack Uncategorized", items)
	}
	ux42.open = true
	a.ux42Pick(sbUncat, false)
	if a.ux72SpaceOf(sbUncat) != work {
		t.Fatalf("Uncategorized not in the workspace")
	}
	if got := ids(); len(got) != 2 || got[0] != "e" || got[1] != "g" {
		t.Fatalf("workspace lists %v, want [e g]", got)
	}
	if a.ux39Active() != "" || a.ux72Count(*a.ux72Cur()) != "1" {
		t.Fatalf("active %q count %s", a.ux39Active(), a.ux72Count(*a.ux72Cur()))
	}
	a.sbProjBuild()
	if gs := a.sb.proj.groups; len(gs) != 1 || gs[0].id != sbUncat {
		t.Fatalf("groups %+v, want Uncategorized alone", gs)
	}
	a.ux42Pick("p", false)
	if got := ids(); len(got) != 3 {
		t.Fatalf("workspace lists %v, want all three", got)
	}
	if len(a.ux42Items("zzz")) != 0 {
		t.Fatalf("a search matching nothing lists %v", a.ux42Items("zzz"))
	}
}

// Switching workspaces replaces the list at once: the old workspace's rows
// leave no ghosts fading and folding over the new ones (Discord: Sloan,
// 切换工作区延迟显示项目).
func TestUx72SwitchNoGhosts(t *testing.T) {
	old := cvLocalPath
	dir := t.TempDir()
	cvLocalPath = func() string { return filepath.Join(dir, "ls.json") }
	t.Cleanup(func() {
		cvLocalPath = old
		ux39Scope, ux39Loaded = "", false
		ux72Active, ux72Loaded = "", false
	})
	ux39Scope, ux39Loaded = "", true
	ux72Active, ux72Loaded = "", true

	sp := func(s string) *string { return &s }
	a := &App{unread: map[string]bool{}, states: map[string]*threadState{}, generating: map[string]bool{}, settingsTree: map[string]any{}, threadsReady: true}
	a.sb.workspaces = []api.Workspace{{ID: "p", Name: "Proj"}, {ID: "q", Name: "Other"}}
	a.threads = []api.Thread{
		{ID: "a", Title: "A", WorkspaceID: sp("p")},
		{ID: "c", Title: "C", WorkspaceID: sp("q")},
	}
	a.sbVisible()
	wa := a.ux72Create("A")
	a.ux72Move("p", wa)
	wb := a.ux72Create("B")
	a.ux72Move("q", wb)
	a.ux72Select(wa)
	a.sbVisible()
	a.ux72Select(wb)
	if v := a.sbVisible(); len(v) != 1 || a.threads[v[0]].ID != "c" {
		t.Fatalf("workspace B lists %v", v)
	}
	if n := len(a.sb.mo.ghosts); n != 0 {
		t.Fatalf("switching left %d ghosts: %+v", n, a.sb.mo.ghosts)
	}
	if rows := a.sbRows(); len(rows) != 1 {
		t.Fatalf("rows %v, want only workspace B's", rows)
	}
	// A chat archived in place still fades out.
	a.threads = a.threads[:1]
	a.sbTouch()
	a.ux72Select("")
	a.sbVisible()
	a.threads = append(a.threads, api.Thread{ID: "z", Title: "Z", WorkspaceID: sp("p")})
	a.sbTouch()
	a.sbVisible()
	a.threads = a.threads[:1]
	a.sbTouch()
	a.sbVisible()
	if !a.sb.mo.hasGhost("z") {
		t.Fatalf("a row that left in place has no ghost")
	}
}

// A chat started in a new, empty workspace lands in it: its project (here
// none, so Uncategorized) joins the workspace, and the chat stays listed
// (Discord: jym). A project already in another workspace stays put.
func TestUx72NewChatLandsInThePickedWorkspace(t *testing.T) {
	old := cvLocalPath
	dir := t.TempDir()
	cvLocalPath = func() string { return filepath.Join(dir, "ls.json") }
	t.Cleanup(func() {
		cvLocalPath = old
		ux39Scope, ux39Loaded = "", false
		ux72Active, ux72Loaded = "", false
		ux42 = ux42State{}
	})
	ux39Scope, ux39Loaded = "", true
	ux72Active, ux72Loaded = "", true

	sp := func(s string) *string { return &s }
	a := &App{unread: map[string]bool{}, states: map[string]*threadState{}, generating: map[string]bool{}, settingsTree: map[string]any{}}
	a.sb.workspaces = []api.Workspace{{ID: "p", Name: "Proj"}, {ID: "q", Name: "Other"}}
	a.threads = []api.Thread{{ID: "a", Title: "A", WorkspaceID: sp("p")}}
	ids := func() (out []string) {
		for _, i := range a.sbVisible() {
			out = append(out, a.threads[i].ID)
		}
		return
	}
	home := a.ux72Create("Home")
	a.ux72Move("q", home)
	work := a.ux72Create("Work") // picked, empty
	n := api.Thread{ID: "n", Title: "New"}
	a.threads = append(a.threads, n)
	a.current = "n"
	a.ux72Adopt(&n)
	if a.ux72SpaceOf(sbUncat) != work {
		t.Fatalf("uncategorized not filed into the workspace: %+v", a.ux72Spaces())
	}
	if got := ids(); len(got) != 1 || got[0] != "n" {
		t.Fatalf("work lists %v", got)
	}
	m := api.Thread{ID: "m", Title: "M", WorkspaceID: sp("q")} // q is Home's
	a.threads = append(a.threads, m)
	a.ux72Adopt(&m)
	if a.ux72SpaceOf("q") != home {
		t.Fatalf("q moved out of Home: %+v", a.ux72Spaces())
	}
	a.ux72Select("")
	o := api.Thread{ID: "o", Title: "O", WorkspaceID: sp("p")}
	a.ux72Adopt(&o) // no workspace picked: nothing moves
	if a.ux72SpaceOf("p") != "" {
		t.Fatal("adopted with no workspace picked")
	}
}

// A remote chat's workspaces are its host's: the Mac driving a Windows
// Alma showed none of the workspaces made on Windows, and made new ones
// in its own settings (Discord: jym).
func TestUx72SpacesOnRemoteChatAreTheHosts(t *testing.T) {
	old := cvLocalPath
	dir := t.TempDir()
	cvLocalPath = func() string { return filepath.Join(dir, "ls.json") }
	t.Cleanup(func() {
		cvLocalPath = old
		ux39Scope, ux39Loaded = "", false
		ux72Active, ux72Loaded = "", false
		ux42 = ux42State{}
	})
	ux39Scope, ux39Loaded = "", true
	ux72Active, ux72Loaded = "", true

	r := New()
	r.settingsTree = map[string]any{"ui": map[string]any{ux72UIKey: []any{
		map[string]any{"id": "mac", "name": "Mac space", "projects": []any{"m"}},
	}}}
	k := New()
	k.rc.parent = r
	k.rcSync()
	k.rcApplyHostUI(map[string]any{ux72UIKey: []any{
		map[string]any{"id": "win", "name": "Windows space", "projects": []any{"w"}},
	}, "panelWidth": 300})
	if sps := k.ux72Spaces(); len(sps) != 1 || sps[0].ID != "win" || sps[0].Projects[0] != "w" {
		t.Fatalf("remote chat workspaces: %+v", sps)
	}
	if items := k.ux42Items(""); len(items) < 3 || items[1] != "space:win" || items[2] != "+new" {
		t.Fatalf("remote picker items: %v", items)
	}
	k.ux72Select("win")
	if cur := k.ux72Cur(); cur == nil || cur.Name != "Windows space" {
		t.Fatalf("picked remote workspace: %+v", cur)
	}
	if cur := r.ux72Cur(); cur != nil {
		t.Fatalf("this computer picked another computer's workspace: %+v", cur)
	}
	id := k.ux72Create("New on Windows")
	if sps := k.ux72Spaces(); len(sps) != 2 || sps[1].ID != id {
		t.Fatalf("created on the host: %+v", sps)
	}
	if sps := r.ux72Spaces(); len(sps) != 1 || sps[0].ID != "mac" {
		t.Fatalf("this computer's workspaces changed: %+v", sps)
	}
}

// An archived project is gone from the sidebar; the footer's picker and
// a workspace's count leave it out too, though it stays filed in the
// workspace in case it comes back (Discord: Lifesign).
func TestUx72ArchivedProject(t *testing.T) {
	old := cvLocalPath
	dir := t.TempDir()
	cvLocalPath = func() string { return filepath.Join(dir, "ls.json") }
	t.Cleanup(func() {
		cvLocalPath = old
		ux39Scope, ux39Loaded = "", false
		ux72Active, ux72Loaded = "", false
		ux42 = ux42State{}
	})
	ux39Scope, ux39Loaded = "", true
	ux72Active, ux72Loaded = "", true

	at := "2026-12-04T01:00:00Z"
	a := &App{unread: map[string]bool{}, states: map[string]*threadState{}, generating: map[string]bool{}, settingsTree: map[string]any{}}
	a.sb.workspaces = []api.Workspace{
		{ID: "p", Name: "Proj"},
		{ID: "z", Name: "Gone", ArchivedAt: &at},
	}
	for _, ws := range a.ux42Projects("") {
		if ws.ID == "z" {
			t.Fatalf("picker lists the archived project")
		}
	}
	if n := len(a.mvProjects()); n != 1 {
		t.Fatalf("move-to lists %d projects", n)
	}
	focus := a.ux72Create("Focus")
	a.ux72Move("p", focus)
	a.ux72Move("z", focus)
	if got := a.ux72Count(*a.ux72Cur()); got != "1" {
		t.Fatalf("count %q", got)
	}
	if sc, ok := a.ux72Scopes(); !ok || len(sc) != 1 || sc[0] != "p" {
		t.Fatalf("scopes %v %v", sc, ok)
	}
	a.sb.workspaces[1].ArchivedAt = nil // unarchived, it is back in place
	if got := a.ux72Count(*a.ux72Cur()); got != "2" {
		t.Fatalf("count after unarchive %q", got)
	}
}

// A second window keeps its own project filter and workspace pick, starting
// from its opener's; only the first window's are saved (Discord: jym).
func TestNwScopePerWindow(t *testing.T) {
	old := cvLocalPath
	dir := t.TempDir()
	cvLocalPath = func() string { return filepath.Join(dir, "ls.json") }
	t.Cleanup(func() {
		cvLocalPath = old
		ux39Scope, ux39Loaded = "", false
		ux72Active, ux72Loaded = "", false
	})
	ux39Scope, ux39Loaded = "", true
	ux72Active, ux72Loaded = "", true
	mk := func() *App {
		a := &App{unread: map[string]bool{}, states: map[string]*threadState{}, generating: map[string]bool{}, settingsTree: map[string]any{}}
		a.sb.workspaces = []api.Workspace{{ID: "p", Name: "A"}, {ID: "q", Name: "B"}}
		return a
	}
	first := mk()
	first.ux39Set("p")
	second := mk()
	second.nw.parent = first
	pr, sp := first.nwScopeGet()
	second.nw.scope = &nwScope{project: pr, space: sp} // as nwOpen does
	if got := second.ux39Active(); got != "p" {
		t.Fatalf("second window starts from the opener's filter, got %q", got)
	}
	second.ux39Set("q")
	if got := first.ux39Active(); got != "p" {
		t.Fatalf("first window kept to A, got %q", got)
	}
	if got := second.ux39Active(); got != "q" {
		t.Fatalf("second window keeps to B, got %q", got)
	}
	if v, _ := cvLocalGet(ux39Key); v != "p" {
		t.Fatalf("only the first window's filter is saved, got %q", v)
	}
	second.ux39Set("p") // the same project in both is fine too
	if first.ux39Active() != "p" || second.ux39Active() != "p" {
		t.Fatal("both windows on A")
	}
}
