package server

import (
	"runtime"
	"testing"
	"time"

	_ "time/tzdata"
)

// G362: the gauge and the turn builders name the zone as hostTimeZone
// does: Node's spelling, which Go can still load, and on Windows the zone
// ICU detects.
func TestG362HostZone(t *testing.T) {
	for _, c := range []struct{ env, want string }{
		{"TZ=Asia/Kolkata", "Asia/Calcutta"},
		{"TZ=:Europe/Paris", ""}, // a TZ of another shape is Node's
		{"TZ=Bogus/Zone", ""},
	} {
		s := &Server{nodeEnv: []string{c.env}}
		got := s.hostZone()
		if got != c.want {
			t.Fatalf("%s: %q, want %q", c.env, got, c.want)
		}
		if got != "" {
			if _, err := time.LoadLocation(got); err != nil {
				t.Fatalf("%s: Go cannot load %q: %v", c.env, got, err)
			}
		}
	}
	if runtime.GOOS != "windows" {
		return
	}
	saved := winZoneProbe
	t.Cleanup(func() { winZoneProbe = saved })
	winZoneProbe = func() (winZoneInfo, bool) { return winZoneInfo{key: "China Standard Time", region: "CN"}, true }
	if got := (&Server{}).hostZone(); got != "Asia/Shanghai" {
		t.Fatalf("windows: %q", got)
	}
	winZoneProbe = func() (winZoneInfo, bool) { return winZoneInfo{}, false }
	if got := (&Server{}).hostZone(); got != "" {
		t.Fatalf("unreadable: %q", got)
	}
}
