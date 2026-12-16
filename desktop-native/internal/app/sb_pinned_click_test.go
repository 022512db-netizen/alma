package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// TestSBPinnedClickAfterSettings reproduces pinned threads in Project mode
// becoming permanently unclickable after opening and closing Settings (or
// waiting past ux21OwnFor) while the pinned thread is also listed in its
// project below, and after a layout shift above the Pinned section.
func TestSBPinnedClickAfterSettings(t *testing.T) {
	run := func(t *testing.T, retro bool) {
		a, _ := liveApp()
		a.sidebarMode = "project"
		a.settingsTree = map[string]any{
			"ui": map[string]any{"sidebarMode": "project"},
		}
		if retro {
			a.settingsTree["themeConfig"] = map[string]any{
				"lightTheme": "win98",
				"darkTheme":  "win98",
			}
		}
		wsID := "ws-1"
		a.sb.workspaces = []api.Workspace{
			{ID: wsID, Name: "DemoProject", Path: "/tmp/demo"},
		}
		a.sb.wsAsked = true
		a.sb.wsLoaded = true

		now := time.Now().UTC()
		at := func(d time.Duration) string { return now.Add(-d).Format(time.RFC3339) }
		slot1 := 1
		a.threads = []api.Thread{
			{ID: "t-pin", Title: "Pinned Chat", WorkspaceID: &wsID, SidebarPinSlot: &slot1, UpdatedAt: at(time.Minute)},
			{ID: "t-cur", Title: "Current Chat", WorkspaceID: &wsID, UpdatedAt: at(0)},
		}
		for _, th := range a.threads {
			a.state(th.ID).data = &api.ThreadWithMessages{Thread: th}
		}
		a.current = "t-cur"
		a.sbTouch()

		tt := ui.NewTester(a.View, 1200, 800)
		frames := func(n int, dt time.Duration) {
			for range n {
				tt.Advance(dt)
				tt.Frame()
			}
		}
		frames(5, 16*time.Millisecond)

		// Find the Pinned row (the top-most "Pinned Chat", above the Projects list).
		pinRect, ok := tt.Find("Pinned Chat")
		if !ok {
			t.Fatalf("pinned row not found; texts=%q", tt.Texts())
		}
		px, py := pinRect.X+pinRect.W/2, pinRect.Y+pinRect.H/2

		// Open Settings, render it while time passes past ux21OwnFor, then close Settings.
		a.showSettings("general", "")
		st := ui.NewTester(a.SettingsView, 980, 740)
		st.Frame()
		frames(4, 500*time.Millisecond) // 2s elapsed while Settings is open
		a.closeSettings()
		frames(4, 16*time.Millisecond)

		// Click the pinned thread row — it must switch to t-pin on the first click.
		tt.Move(px, py)
		frames(2, 16*time.Millisecond)
		tt.ClickAt(px, py)
		frames(2, 16*time.Millisecond)
		if a.current != "t-pin" {
			t.Fatalf("first click on pinned row after closing Settings did not open t-pin (current=%q)", a.current)
		}

		// Switch back, collapse the project so t-pin is no longer in projList,
		// and trigger a height shift above Pinned (Running status section).
		a.navigate("t-cur")
		a.sb.projCollapsed[wsID] = true
		a.sb.proj.rev++
		frames(5, 16*time.Millisecond)

		// Wait past ux21OwnFor so the next layout shift is not treated as user-owned.
		frames(4, 500*time.Millisecond)

		// Cause a shift above Pinned (another thread starts generating, showing Status section).
		if !retro {
			a.threads = append(a.threads, api.Thread{ID: "t-run", Title: "Running Chat", WorkspaceID: &wsID, UpdatedAt: at(2 * time.Minute)})
			a.state("t-run").data = &api.ThreadWithMessages{Thread: a.threads[len(a.threads)-1]}
			a.generating["t-run"] = true
			a.sbTouch()
			frames(40, 20*time.Millisecond) // 800ms: animation + ux21ShiftDelay fully settled

			shiftedRect, ok := tt.Find("Pinned Chat")
			if !ok {
				t.Fatalf("shifted pinned row not found")
			}
			sx, sy := shiftedRect.X+shiftedRect.W/2, shiftedRect.Y+shiftedRect.H/2
			tt.Move(sx, sy)
			frames(2, 16*time.Millisecond)
			tt.ClickAt(sx, sy)
			frames(2, 16*time.Millisecond)
			if a.current != "t-pin" {
				t.Fatalf("click on pinned row after settled shift above Pinned did not open t-pin (current=%q)", a.current)
			}
		}
	}

	t.Run("modern", func(t *testing.T) { run(t, false) })
	t.Run("retro", func(t *testing.T) { run(t, true) })
}
