package app

import (
	"image/png"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/api"
)

// TestLbSidebarGroups draws the project-mode sidebar with several projects
// and their chats, light and dark (ALMA_LB_SHOTS saves them): each project
// has to read as one group, its chats under its header (X, 2026-12-01:
// "the sidebar's grouping by project isn't clear enough").
func TestLbSidebarGroups(t *testing.T) {
	a, _ := liveApp()
	a.settingsTree = map[string]any{}
	a.sidebarMode = "project"
	now := time.Now().UTC().Format(time.RFC3339)
	ws := func(id, name, path string) api.Workspace {
		return api.Workspace{ID: id, Name: name, Path: path, ShowInList: true, CreatedAt: now}
	}
	a.sb.workspaces = []api.Workspace{ws("p1", "aurora", "/src/aurora"), ws("p2", "mango-shop", "/src/mango"), ws("p3", "violet", "/src/violet")}
	a.threads = nil
	titles := []string{"Fix the hero animation", "Ship pricing page", "Dark mode tokens", "Cart totals round wrong", "Checkout copy", "Theme tokens", "Backup cron", "Release notes"}
	for i, w := range []string{"p1", "p1", "p1", "p2", "p2", "p3", "p3", ""} {
		id := "t" + itoa(i+1)
		th := api.Thread{ID: id, Title: titles[i], UpdatedAt: now}
		if w != "" {
			w := w
			th.WorkspaceID = &w
		}
		a.threads = append(a.threads, th)
	}
	a.current = "t2"
	a.state("t2").data = &api.ThreadWithMessages{Thread: a.threads[1]}
	for _, dark := range []bool{false, true} {
		tt := ui.NewTester(a.View, 1100, 760)
		tt.SetScale(2)
		tt.SetDark(dark)
		for i := 0; i < 40; i++ {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
		for _, s := range []string{"aurora", "mango-shop", "violet", "Checkout copy"} {
			if !tt.HasText(s) {
				t.Fatalf("no %q: %v", s, tt.Texts())
			}
		}
		if dir := os.Getenv("ALMA_LB_SHOTS"); dir != "" {
			name := "lb-groups"
			if dark {
				name += "-dark"
			}
			f, _ := os.Create(dir + "/" + name + ".png")
			png.Encode(f, tt.Image())
			f.Close()
		}
	}
}
