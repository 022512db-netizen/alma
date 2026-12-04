package app

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// The list's Add Project row shows how many projects and chats there are,
// as the PROJECTS header did before the Magpie side-nav dropped them
// (Discord: Lifesign); they come up under the pointer. The header itself
// is gone (the user: "这一行有点丑"): only the retro tree keeps it.
func TestSbProjectHeaderCounts(t *testing.T) {
	s := func(v string) *string { return &v }
	a, _ := liveApp()
	a.settingsTree = map[string]any{}
	a.sidebarMode = "project"
	a.sb.workspaces = []api.Workspace{{ID: "p1", Name: "Website"}, {ID: "p2", Name: "Backend"}}
	now := time.Now().UTC()
	a.threads = nil
	for i := 0; i < 7; i++ {
		ws := "p1"
		if i >= 3 {
			ws = "p2"
		}
		a.threads = append(a.threads, api.Thread{ID: fmt.Sprintf("c%d", i), Title: fmt.Sprintf("Chat %d", i), WorkspaceID: s(ws),
			UpdatedAt: now.Add(-time.Duration(i) * time.Minute).Format(time.RFC3339)})
	}
	a.sidebarShown = true
	a.sbTouch()
	tt := ui.NewTester(a.View, 1100, 760)
	tt.SetScale(2)
	for i := 0; i < 20; i++ {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
	if a.sb.proj.projects != 2 || a.sb.proj.total != 7 {
		t.Fatalf("counts %d / %d, want 2 / 7", a.sb.proj.projects, a.sb.proj.total)
	}
	if _, ok := tt.Find("Projects"); ok {
		t.Fatalf("the PROJECTS header is back; texts: %q", tt.Texts())
	}
	hdr, ok := tt.Find("Add Project")
	if !ok {
		t.Fatalf("no Add Project row; texts: %q", tt.Texts())
	}
	if last, ok := tt.Find("Chat 6"); !ok || last.Y > hdr.Y {
		t.Fatalf("Add Project at y %.1f is not under the last chat (%v); texts: %q", hdr.Y, last, tt.Texts())
	}
	tt.Move(hdr.X+hdr.W/2, hdr.Y+hdr.H/2)
	for i := 0; i < 20; i++ {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
	slash, ok := tt.Find("/")
	if !ok {
		t.Fatalf("the Add Project row has no counts; texts: %q", tt.Texts())
	}
	onRow := func(s string) bool {
		for _, r := range tt.FindAll(s) {
			if r.Y < slash.Y+slash.H && slash.Y < r.Y+r.H {
				return true
			}
		}
		return false
	}
	if !onRow("2") || !onRow("7") {
		t.Fatalf("the Add Project row does not read 2 / 7; texts: %q", tt.Texts())
	}
}
