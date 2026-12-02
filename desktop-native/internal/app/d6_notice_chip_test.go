package app

import (
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// TestD6RunChipLabel: a routine's report from its own run (a type message
// notice of kind routine, or one with a jobId) wears the Cron chip its
// in-conversation reply does; it went without (Discord: Taichi94).
func TestD6RunChipLabel(t *testing.T) {
	for _, tc := range []struct {
		meta  api.D6NoticeMeta
		label string
		cron  bool
	}{
		{api.D6NoticeMeta{Type: "routine", Title: "Daily"}, "Cron: Daily", true},
		{api.D6NoticeMeta{Type: "message", Kind: "routine", RunID: "r", Title: "Daily"}, "Cron: Daily", true},
		{api.D6NoticeMeta{Type: "message", JobID: "j", Title: "Daily"}, "Cron: Daily", true},
		{api.D6NoticeMeta{Type: "message", Kind: "dispatch", RunID: "r", Title: "Flights"}, "Flights", false},
		{api.D6NoticeMeta{Type: "approval", Kind: "routine", RunID: "r", Title: "Daily"}, "", false},
		{api.D6NoticeMeta{Type: "message", Title: "Budget"}, "", false},
	} {
		label, icon, ok := d6RunChipLabel(tc.meta)
		if label != tc.label || ok != (tc.label != "") || (ok && (icon == pjiAlarmClock) != tc.cron) {
			t.Errorf("%+v: %q %v, want %q (cron %v)", tc.meta, label, ok, tc.label, tc.cron)
		}
	}
}

// TestD6ClippedReport: a report cut by an older server (1500 UTF-16 units,
// ending "…") gets Open full text from its run; a whole one does not.
func TestD6ClippedReport(t *testing.T) {
	long := ""
	for len(utf16.Encode([]rune(long))) < 1400 {
		long += "今天的汇报内容，"
	}
	for _, tc := range []struct {
		text string
		want bool
	}{
		{long + "\n\n…", true},
		{long + "…", true},
		{long + "。", false},
		{"短的汇报…", false},
		{strings.Repeat("长", 3000) + "…", false},
	} {
		if got := d6ClippedReport(tc.text); got != tc.want {
			t.Errorf("%d units, ends %q: %v, want %v", len(utf16.Encode([]rune(tc.text))), tc.text[len(tc.text)-6:], got, tc.want)
		}
	}
}
