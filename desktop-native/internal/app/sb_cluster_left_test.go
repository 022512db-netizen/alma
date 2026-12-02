package app

import "testing"

// TestSbClusterLeftOffMac: over an open sidebar the top cluster moves right
// only on macOS, where the traffic lights hold the window's left end; on
// Windows and Linux it stays at the left, as with the sidebar closed — pushed
// right it left the corner empty, as if kept for traffic lights (Discord: WuSix).
func TestSbClusterLeftOffMac(t *testing.T) {
	defer func(g string) { gwmGOOS = g }(gwmGOOS)
	a := &App{}
	a.sb.width = 300
	for _, goos := range []string{"windows", "linux"} {
		gwmGOOS = goos
		if open, closed := a.sbClusterRest(true), a.sbClusterRest(false); open != closed || open != 16 {
			t.Fatalf("%s: cluster at %v open, %v closed; want 16 for both", goos, open, closed)
		}
	}
	gwmGOOS = "darwin"
	if x := a.sbClusterRest(true); x+sbClusterW < 300-20 {
		t.Fatalf("darwin: an open sidebar's cluster ends at %v, not at the rows' right edge", x+sbClusterW)
	}
}
