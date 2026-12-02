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

// TestSbMinWFitsCluster: on macOS the narrowest sidebar still holds the
// whole cluster — toggle, back, forward, search and the new-chat pen —
// inside it; at 200 macOS 26's traffic lights pushed the pen past the
// hairline onto the chat (Discord: 奕枢).
func TestSbMinWFitsCluster(t *testing.T) {
	defer func(g string) { gwmGOOS = g }(gwmGOOS)
	gwmGOOS = "darwin"
	a := &App{}
	a.sb.width = sbClampW(200)
	if end := a.sbClusterRest(true) + sbClusterW; end > a.sb.width-sbClusterEndPad+0.01 {
		t.Fatalf("at the narrowest sidebar (%v) the cluster ends at %v, past %v", a.sb.width, end, a.sb.width-sbClusterEndPad)
	}
	if a.sb.width <= 200 {
		t.Fatalf("darwin minimum %v; macOS 26's traffic lights and five buttons need more than 200", a.sb.width)
	}
	for _, goos := range []string{"windows", "linux"} {
		gwmGOOS = goos
		if w := sbClampW(200); w != 200 {
			t.Fatalf("%s: minimum %v, want 200", goos, w)
		}
	}
}
