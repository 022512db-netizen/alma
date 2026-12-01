package crystal

import (
	"testing"
	"time"
)

// An entity's 时间 is drawn from when its materials were said or written
// when the clerk leaves it empty (Discord: tangcuyu). Node's timeSpan.
func TestPrefillTimeSpan(t *testing.T) {
	loc := time.Local
	time.Local = time.FixedZone("CST", 8*3600)
	defer func() { time.Local = loc }()
	if got := recordedAt("2026-12-01T06:03:00.000Z"); got != "（记录于 2026-12-01 14:03）" {
		t.Fatalf("recordedAt %q", got)
	}
	if recordedAt("") != "" {
		t.Fatal("an unreadable time is no prefix")
	}
	if got := timeSpan([]source{{at: "2026-12-01T06:03:00Z"}}); got != "2026-12-01" {
		t.Fatalf("one day: %q", got)
	}
	got := timeSpan([]source{{at: "2026-12-01T06:03:00Z"}, {at: "2026-11-28T01:05:00.123Z"}, {at: "bad"}})
	if got != "2026-11-28 至 2026-12-01" {
		t.Fatalf("span: %q", got)
	}
	if timeSpan([]source{{at: ""}}) != "" {
		t.Fatal("no readable time, no span")
	}
}
