package app

import (
	"runtime"
	"testing"
)

// On a tiling WM that hides the window controls (Omarchy/Hyprland), the
// top-right corner is bare: the crew pill and the Outputs & Sources corner
// sit at the edge as on macOS, not 116px in (Discord: alextjy).
func TestGwmBareCornerTilingWM(t *testing.T) {
	saved := gwmHide
	t.Cleanup(func() { gwmHide = saved })
	gwmHideOnce.Do(func() {})

	gwmHide = true
	if !gwmBareCorner() {
		t.Fatal("hidden controls: corner should be bare")
	}
	if got := (&App{}).cvCrewPillRight(); got != 45.5+cvCrewPaneInset {
		t.Fatalf("crew pill right = %v, want %v", got, 45.5+cvCrewPaneInset)
	}

	gwmHide = false
	if runtime.GOOS != "darwin" {
		if gwmBareCorner() {
			t.Fatal("drawn controls: corner should not be bare")
		}
		if got := (&App{}).cvCrewPillRight(); got != 116+cvCrewPaneInset {
			t.Fatalf("crew pill right = %v, want %v", got, 116+cvCrewPaneInset)
		}
	}
}
