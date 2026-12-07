//go:build linux && (amd64 || arm64)

package linux

import "testing"

// TestTrayName: a tray given an ID keeps it from run to run, so a panel
// (Waybar, Noctalia) that pinned the icon finds it again after a restart;
// it was mygo-<pid>-1 (Discord: lantian_x).
func TestTrayName(t *testing.T) {
	for _, c := range []struct {
		id     string
		pid, n int
		want   string
	}{
		{"alma", 1800, 1, "alma"},
		{"alma", 2200, 1, "alma"},
		{"alma", 1800, 2, "alma-2"},
		{"", 1800, 1, "mygo-1800-1"},
	} {
		if got := trayName(c.id, c.pid, c.n); got != c.want {
			t.Errorf("trayName(%q, %d, %d) = %q, want %q", c.id, c.pid, c.n, got, c.want)
		}
	}
}
