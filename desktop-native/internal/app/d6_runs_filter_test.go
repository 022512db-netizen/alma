package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// The background runs list can hide the runs that had nothing to report
// and be searched (Discord DM: Been).
func TestD6FilterRuns(t *testing.T) {
	runs := []api.D6BackgroundRun{
		{ID: "a", Status: "done", Title: "Morning check", Summary: "Nothing to report"},
		{ID: "b", Status: "done", Title: "Inbox", Summary: "Two invoices need you"},
		{ID: "c", Status: "failed", Title: "Deploy watch", Error: "timeout"},
		{ID: "d", Status: "done", Title: "Quiet tools run"},
		{ID: "e", Status: "running", Title: "Now"},
	}
	ids := func(rs []api.D6BackgroundRun) string {
		s := ""
		for _, r := range rs {
			s += r.ID
		}
		return s
	}
	if got := ids(d6FilterRuns(runs, false, "")); got != "abcde" {
		t.Fatalf("all = %q", got)
	}
	if got := ids(d6FilterRuns(runs, true, "")); got != "bce" {
		t.Fatalf("hide quiet = %q", got)
	}
	if got := ids(d6FilterRuns(runs, false, "INVOICE")); got != "b" {
		t.Fatalf("search summary = %q", got)
	}
	if got := ids(d6FilterRuns(runs, true, "timeout")); got != "c" {
		t.Fatalf("search error = %q", got)
	}
	many := make([]api.D6BackgroundRun, d6RunsFetch)
	for i := range many {
		many[i] = api.D6BackgroundRun{ID: "x", Status: "done", Summary: "said"}
	}
	if n := len(d6FilterRuns(many, false, "")); n != d6RunsShown {
		t.Fatalf("shown = %d, want %d", n, d6RunsShown)
	}
}
