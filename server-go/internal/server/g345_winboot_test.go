package server

import (
	"context"
	"runtime"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/herdr"
)

// G345: the boot's hooks.json check finds the home Node's os.homedir()
// does, USERPROFILE on Windows; HOME alone left every Windows launch to Node.
func TestG345BootHome(t *testing.T) {
	ctx := context.Background()
	db := g23DB(t)
	now := time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)
	homeVar, other := "HOME", "USERPROFILE"
	if runtime.GOOS == "windows" {
		homeVar, other = other, homeVar
	}
	need := func(env ...string) string {
		s := &Server{herdrRT: &herdr.Runtime{}, nodeEnv: env}
		return s.bootNeedMore(ctx, db, now)
	}
	home := t.TempDir()
	if got := need(homeVar + "=" + home); got != "" {
		t.Fatalf("%s set: %q", homeVar, got)
	}
	if got := need(other + "=" + home); got != "hooks.json unknown (no HOME)" {
		t.Fatalf("only %s: %q", other, got)
	}
	if got := need(); got != "hooks.json unknown (no HOME)" {
		t.Fatalf("no home: %q", got)
	}
}

// G345: Windows names its zone as ICU does (windowsZones, the user's
// region, else "001"); a clock with daylight time off stays with Node.
func TestG345WindowsZone(t *testing.T) {
	for _, c := range []struct {
		z    winZoneInfo
		want string
	}{
		{winZoneInfo{key: "China Standard Time", region: "US"}, "Asia/Shanghai"},
		{winZoneInfo{key: "China Standard Time", region: "HK"}, "Asia/Hong_Kong"},
		{winZoneInfo{key: "China Standard Time"}, "Asia/Shanghai"},
		{winZoneInfo{key: "Eastern Standard Time", region: "CA"}, "America/Toronto"},
		{winZoneInfo{key: "India Standard Time", region: "IN"}, "Asia/Calcutta"},
		{winZoneInfo{key: "China Standard Time", region: "CN", dstOff: true}, ""},
		{winZoneInfo{key: "Nowhere Standard Time"}, ""},
		{winZoneInfo{}, ""},
	} {
		got, ok := windowsZoneID(c.z)
		if got != c.want || ok != (c.want != "") {
			t.Fatalf("%+v: %q %v", c.z, got, ok)
		}
	}
	if runtime.GOOS != "windows" {
		return
	}
	saved := winZoneProbe
	t.Cleanup(func() { winZoneProbe = saved })
	for _, c := range []struct {
		env  []string
		z    winZoneInfo
		read bool
		want string
	}{
		{nil, winZoneInfo{key: "China Standard Time", region: "US"}, true, "Asia/Shanghai"},
		{nil, winZoneInfo{key: "India Standard Time", region: "IN"}, true, "Asia/Calcutta"}, // G351: ICU's id is Node's
		{nil, winZoneInfo{key: "UTC"}, true, "UTC"},                               // G351: Etc/UTC is UTC
		{nil, winZoneInfo{key: "China Standard Time"}, false, ""},
		{nil, winZoneInfo{key: "W. Europe Standard Time", dstOff: true}, true, ""},
		{[]string{"TZ=Europe/Paris"}, winZoneInfo{key: "China Standard Time"}, true, "Europe/Paris"},
		{[]string{"TZ=Asia/Kolkata"}, winZoneInfo{key: "China Standard Time"}, true, "Asia/Calcutta"}, // G351: as Node names it
		{[]string{"TZ=Bogus/Zone"}, winZoneInfo{key: "China Standard Time"}, true, ""},
	} {
		z, read := c.z, c.read
		winZoneProbe = func() (winZoneInfo, bool) { return z, read }
		s := &Server{nodeEnv: c.env}
		got, ok := s.hostTimeZone()
		if got != c.want || ok != (c.want != "") {
			t.Fatalf("%v %+v: %q %v", c.env, c.z, got, ok)
		}
	}
}
