package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// A scheduled task is found by its name and lands on its card.
func TestSettingsSearchFindsScheduledTask(t *testing.T) {
	a, _ := liveApp()
	cs := pageState[cronState](&a.sw, "cron")
	cs.asked, cs.loaded = true, true
	cs.jobs = []api.CronJob{{ID: "j1", Name: "Morning digest"}}
	hits := a.settingsSearch("digest")
	if len(hits) == 0 || hits[0].tab != "cron" || hits[0].anchor != "settings-cron-j1" {
		t.Fatalf("hits = %+v", hits)
	}
}
