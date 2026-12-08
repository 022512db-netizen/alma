//go:build e2e

package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// TestE2EUx72Spaces: the footer's switcher makes a workspace, checks
// projects into it, keeps the list to them; a project's menu moves one in;
// All shows everything again; the workspaces are saved in settings.
func TestE2EUx72Spaces(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "prefs.json"))
	old := cvLocalPath
	ls := filepath.Join(t.TempDir(), "ls.json")
	cvLocalPath = func() string { return ls }
	t.Cleanup(func() {
		cvLocalPath = old
		ux39Scope, ux39Loaded = "", false
		ux72Active, ux72Loaded = "", false
		ux42 = ux42State{}
	})
	ctx := context.Background()
	c := api.NewClient(base)
	mk := func(name, title string) string {
		ws, err := c.WSCreateWorkspace(ctx, t.TempDir(), name, "")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.CreateThread(ctx, map[string]any{"title": title, "workspaceId": ws.ID}); err != nil {
			t.Fatal(err)
		}
		return ws.ID
	}
	idA, idB, idC := mk("Orchid", "Orchid notes"), mk("Pine", "Pine notes"), mk("Quartz", "Quartz notes")
	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.View, 1280, 820)
	tt.SetScale(2)
	a.Connect(base)
	t.Cleanup(a.Close)
	p.until(t, "connect", 20*time.Second, tt, func() bool {
		return a.connected && a.threadsReady && a.settingsTree != nil && a.sbWorkspace(idC) != nil
	})
	pjSettle(p, t, tt, 500*time.Millisecond)
	if err := tt.Click("Workspaces and projects"); err != nil {
		t.Fatal(err)
	}
	pjSettle(p, t, tt, 400*time.Millisecond)
	if err := tt.Click("New workspace"); err != nil {
		t.Fatal(err)
	}
	pjSettle(p, t, tt, 200*time.Millisecond)
	tt.Type("Client")
	tt.Key(0, ui.KeyEnter)
	pjSettle(p, t, tt, 300*time.Millisecond)
	if cur := a.ux72Cur(); cur == nil || cur.Name != "Client" {
		t.Fatalf("not created: %+v", cur)
	}
	if err := ux72ClickLast(tt, "Orchid"); err != nil { // the list's, not a row's tag
		t.Fatal(err)
	}
	pjSettle(p, t, tt, 400*time.Millisecond)
	shot(t, tt, "ux72-1-switcher")
	if a.ux72SpaceOf(idA) == "" {
		t.Fatal("Orchid not checked in")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Advance(time.Second)
	pjSettle(p, t, tt, 300*time.Millisecond)
	if _, ok := tt.Find("Pine notes"); ok {
		t.Fatal("a project outside the workspace is listed")
	}
	if _, ok := tt.Find("Orchid notes"); !ok {
		t.Fatal("the workspace's project is not listed")
	}
	shot(t, tt, "ux72-2-scoped")
	// All, then move Quartz in from its own menu.
	if err := tt.Click("Client"); err != nil {
		t.Fatal(err)
	}
	pjSettle(p, t, tt, 300*time.Millisecond)
	if err := tt.Click("All projects"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	pjSettle(p, t, tt, 300*time.Millisecond)
	if _, ok := tt.Find("Pine notes"); !ok {
		t.Fatal("All did not bring every project back")
	}
	a.setSidebarMode("project")
	pjSettle(p, t, tt, 500*time.Millisecond)
	shot(t, tt, "ux72-3a-project-mode")
	if err := tt.RightClick("Quartz"); err != nil {
		t.Fatal(err)
	}
	pjSettle(p, t, tt, 300*time.Millisecond)
	shot(t, tt, "ux72-3-project-menu")
	if err := tt.Click("Client"); err != nil {
		t.Fatal(err)
	}
	pjSettle(p, t, tt, 300*time.Millisecond)
	if a.ux72SpaceOf(idC) == "" {
		t.Fatal("Quartz not moved in")
	}
	// Saved on the server.
	p.until(t, "saved", 5*time.Second, tt, func() bool {
		s, err := c.Settings(ctx)
		if err != nil {
			return false
		}
		var u struct {
			SidebarSpaces []any `json:"sidebarSpaces"`
		}
		_ = json.Unmarshal(s["ui"], &u)
		sps := u.SidebarSpaces
		if len(sps) != 1 {
			return false
		}
		m, _ := sps[0].(map[string]any)
		ps, _ := m["projects"].([]any)
		return m["name"] == "Client" && len(ps) == 2
	})
	// ux73: in the switcher's list a project tags its workspace, and a
	// right-click moves it from there.
	tt.Key(0, ui.KeyEscape)
	pjSettle(p, t, tt, 300*time.Millisecond)
	if err := tt.Click("Workspaces and projects"); err != nil {
		t.Fatal(err)
	}
	pjSettle(p, t, tt, 400*time.Millisecond)
	rs := tt.FindAll("Pine")
	if len(rs) == 0 {
		t.Fatal("Pine not in the list")
	}
	r := rs[len(rs)-1]
	tt.RightClickAt(r.X+r.W/2, r.Y+r.H/2)
	pjSettle(p, t, tt, 400*time.Millisecond)
	shot(t, tt, "ux73-1-list-menu")
	// The menu sits right of the list, past the rows' tags.
	cs := tt.FindAll("Client")
	if len(cs) == 0 {
		t.Fatal("no workspace in the menu")
	}
	m := cs[0]
	for _, x := range cs {
		if x.X > m.X {
			m = x
		}
	}
	tt.ClickAt(m.X+m.W/2, m.Y+m.H/2)
	pjSettle(p, t, tt, 400*time.Millisecond)
	if a.ux72SpaceOf(idB) == "" {
		t.Fatal("Pine not moved in from the list's menu")
	}
	if ux42.menu != "" || !ux42.open {
		t.Fatalf("after the move the menu should close and the list stay: menu=%q open=%v", ux42.menu, ux42.open)
	}
	shot(t, tt, "ux73-2-tagged")
	// The same menu renames the project in place (Discord: jym).
	rs = tt.FindAll("Pine")
	r = rs[len(rs)-1]
	tt.RightClickAt(r.X+r.W/2, r.Y+r.H/2)
	pjSettle(p, t, tt, 400*time.Millisecond)
	rn := tt.FindAll("Rename")
	if len(rn) == 0 {
		t.Fatal("no Rename in the project's menu")
	}
	m = rn[0]
	for _, x := range rn {
		if x.X > m.X {
			m = x
		}
	}
	tt.ClickAt(m.X+m.W/2, m.Y+m.H/2)
	pjSettle(p, t, tt, 300*time.Millisecond)
	if ux42.editing != "proj:"+idB || !ux42.open {
		t.Fatalf("not naming Pine: editing=%q open=%v", ux42.editing, ux42.open)
	}
	tt.Key(ui.Super, ui.KeyA)
	tt.Type("Cedar")
	shot(t, tt, "ux73-3-rename")
	tt.Key(0, ui.KeyEnter)
	pjSettle(p, t, tt, 300*time.Millisecond)
	p.until(t, "renamed", 5*time.Second, tt, func() bool {
		ws, err := c.WSWorkspaces(ctx, false)
		if err != nil {
			return false
		}
		for _, w := range ws {
			if w.ID == idB {
				return w.Name == "Cedar"
			}
		}
		return false
	})
	if _, ok := tt.Find("Cedar"); !ok || !ux42.open {
		t.Fatalf("the list should stay open with the new name: open=%v", ux42.open)
	}
	shot(t, tt, "ux73-4-renamed")
}

// ux72ClickLast clicks the last element showing s: the popover's item,
// drawn over the rows that tag a thread with the same project name.
func ux72ClickLast(tt *ui.Tester, s string) error {
	rs := tt.FindAll(s)
	if len(rs) == 0 {
		return tt.Click(s)
	}
	r := rs[len(rs)-1]
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	return nil
}
