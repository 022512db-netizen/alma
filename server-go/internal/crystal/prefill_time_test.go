package crystal

import (
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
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

func TestPrefillTagAndKeyNormalization(t *testing.T) {
	valid := map[string]bool{
		"turn:abc-1": true,
		"note:7":     true,
	}
	bare := map[string]string{
		"abc-1": "turn:abc-1",
		"7":     "note:7",
	}
	for _, tc := range []struct {
		in, want string
	}{
		{"turn:abc-1", "turn:abc-1"},
		{"[turn:abc-1]", "turn:abc-1"},
		{"[turn:abc-1]（记录于 2026-12-15 10:12）", "turn:abc-1"},
		{"turn:abc-1 (2026-12-15)", "turn:abc-1"},
		{"abc-1", "turn:abc-1"},
		{"[note:7]", "note:7"},
		{"note:999999", ""},
	} {
		if got := normalizePrefillTag(tc.in, valid, bare); got != tc.want {
			t.Errorf("normalizePrefillTag(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	v, _ := jsonx.Parse([]byte(`{"checklist":{"定义":{"value":"内核低开销观测方法","sources":"[turn:abc-1]"}}}`))
	obj := unwrapPrefillObject(v.(*jsonx.Object), []string{"definition"})
	entry := lookupPrefillEntry(obj, "definition")
	if entry == nil || entry.Val("value") != "内核低开销观测方法" {
		t.Fatalf("expected localized wrapped key to resolve: %v", entry)
	}
}
