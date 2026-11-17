package app

import (
	"os"
	"testing"
	"time"
)

func TestTzStepFollowsZoneChange(t *testing.T) {
	read := func(name string) []byte {
		b, err := os.ReadFile("/usr/share/zoneinfo/" + name)
		if err != nil {
			t.Skip("no zoneinfo:", err)
		}
		return b
	}
	sh, sf := read("Asia/Shanghai"), read("America/Los_Angeles")
	cur := sh
	old := tzReadZone
	tzReadZone = func() ([]byte, error) { return cur, nil }
	defer func() { tzReadZone = old }()

	last, _, changed := tzStep("")
	if !changed {
		t.Fatal("first read is a change")
	}
	if _, _, changed := tzStep(last); changed {
		t.Fatal("same zone file is no change")
	}
	cur = sf
	last2, loc, changed := tzStep(last)
	if !changed || last2 == last {
		t.Fatal("a new zone file is a change")
	}
	at := time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC).In(loc)
	if at.Hour() != 4 {
		t.Fatalf("12:00 UTC in Los Angeles = %d:00, want 4:00", at.Hour())
	}
	cur = nil
	if _, _, changed := tzStep(last2); changed {
		t.Fatal("an unreadable zone file keeps the zone")
	}
}
