package app

import (
	"bytes"
	"context"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// An unset schedule is what Alma did before: a check 15s after launch,
// then every 30 minutes, and no restart nobody asked for.
func TestUpdScheduleDefaultKeepsCurrentBehaviour(t *testing.T) {
	for _, g := range []map[string]any{nil, {}, {"updateSchedule": "bogus", "updateTime": "25:99", "autoRestartUpdates": "yes"}} {
		pr := updPrefsOf(g)
		if pr != (updPrefs{schedule: updSchedAuto, at: "04:00"}) {
			t.Errorf("updPrefsOf(%v) = %+v", g, pr)
		}
	}
	started := time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)
	pr := updPrefsOf(nil)
	if got := updNextCheck(pr, started, started, time.Time{}, time.Time{}); !got.Equal(started.Add(15 * time.Second)) {
		t.Errorf("first check at %v, want 15s after launch", got)
	}
	last := started.Add(15 * time.Second)
	if got := updNextCheck(pr, last.Add(time.Minute), started, last, time.Time{}); !got.Equal(last.Add(30 * time.Minute)) {
		t.Errorf("next check at %v, want 30 minutes after the last", got)
	}
	if ok, _ := updCanRestart(updBusy{}); !ok {
		t.Error("an idle computer is not restartable")
	}
	if a := New(); a.updOnBgDownloaded() {
		t.Error("a download armed a restart with the option unset")
	}
}

func TestUpdPrefsOf(t *testing.T) {
	pr := updPrefsOf(map[string]any{"updateSchedule": "daily", "updateTime": "7:5", "autoRestartUpdates": true})
	if pr != (updPrefs{schedule: updSchedDaily, at: "07:05", autoRestart: true}) {
		t.Errorf("got %+v", pr)
	}
	if pr := updPrefsOf(map[string]any{"updateSchedule": "manual"}); pr.schedule != updSchedManual {
		t.Errorf("manual: %+v", pr)
	}
}

func TestUpdNextCheckDaily(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	at := func(d, h, m int) time.Time { return time.Date(2026, 11, d, h, m, 0, 0, loc) }
	pr := updPrefs{schedule: updSchedDaily, at: "04:00"}
	started := at(26, 22, 0) // launched last night
	for _, c := range []struct {
		name                    string
		now, lastTry, lastDaily time.Time
		want                    time.Time
	}{
		// Checked at today's 04:00: tomorrow's.
		{"done today", at(27, 9, 0), time.Time{}, at(27, 4, 0), at(28, 4, 0)},
		// Before 04:00, yesterday's done: today's 04:00.
		{"before the slot", at(27, 2, 0), time.Time{}, at(26, 4, 1), at(27, 4, 0)},
		// At 04:00 the slot is due.
		{"at the slot", at(27, 4, 0), time.Time{}, at(26, 4, 0), at(27, 4, 0)},
		// The computer slept through 04:00: due as soon as it wakes.
		{"slept through", at(27, 8, 0), time.Time{}, at(26, 4, 0), at(27, 4, 0)},
		// A try that got no answer comes back 30 minutes later.
		{"retry", at(27, 4, 5), at(27, 4, 0), at(26, 4, 0), at(27, 4, 30)},
	} {
		if got := updNextCheck(pr, c.now, started, c.lastTry, c.lastDaily); !got.Equal(c.want) {
			t.Errorf("%s: next %v, want %v", c.name, got, c.want)
		}
	}
	// A missed slot waits for the launch's first seconds.
	now := at(27, 9, 0)
	if got := updNextCheck(pr, now, now, time.Time{}, at(26, 4, 0)); !got.Equal(now.Add(15 * time.Second)) {
		t.Errorf("missed slot at launch: %v", got)
	}
	// Local time: the slot is 04:00 where the computer is.
	if s := updSlot("04:00", at(27, 3, 59)); !s.Equal(at(26, 4, 0)) {
		t.Errorf("slot before 04:00 = %v", s)
	}
}

func TestUpdNextCheckManual(t *testing.T) {
	now := time.Now()
	if got := updNextCheck(updPrefs{schedule: updSchedManual, at: "04:00"}, now, now, time.Time{}, time.Time{}); !got.IsZero() {
		t.Errorf("manual schedules a check at %v", got)
	}
}

func TestUpdCanRestartWaitsForIdle(t *testing.T) {
	for _, c := range []struct {
		b    updBusy
		want bool
	}{
		{updBusy{}, true},
		{updBusy{generating: 1}, false},
		{updBusy{cronSoon: true}, false},
		{updBusy{herdrWorking: 2}, false},
		{updBusy{inputKnown: true, inputIdle: time.Minute}, false},
		{updBusy{inputKnown: true, inputIdle: 5 * time.Minute}, true},
		// Typing or clicking in Alma within 30 seconds holds it, the
		// system's idle time known or not (Discord: Alex).
		{updBusy{appUsed: true}, false},
		{updBusy{appUsed: true, inputKnown: true, inputIdle: 5 * time.Minute}, false},
	} {
		if got, why := updCanRestart(c.b); got != c.want {
			t.Errorf("updCanRestart(%+v) = %v (%s), want %v", c.b, got, why, c.want)
		}
	}
}

func TestUpdCronSoon(t *testing.T) {
	now := time.Date(2026, 11, 27, 4, 0, 0, 0, time.UTC)
	ts := func(d time.Duration) *string { s := now.Add(d).Format(time.RFC3339Nano); return &s }
	if updCronSoon([]api.CronJob{{Enabled: true, NextRunAt: ts(time.Hour)}, {Enabled: false, NextRunAt: ts(time.Minute)}}, now) {
		t.Error("an hour away, or disabled, counted as due")
	}
	if !updCronSoon([]api.CronJob{{Enabled: true, NextRunAt: ts(time.Minute)}}, now) {
		t.Error("a task due in a minute not seen")
	}
	if !updCronSoon([]api.CronJob{{Enabled: true, NextRunAt: ts(-30 * time.Second)}}, now) {
		t.Error("a task just due not seen")
	}
}

func TestUpdHerdrWorking(t *testing.T) {
	snap := herdr.Snapshot{Panes: []herdr.Pane{{AgentStatus: herdr.StatusWorking}, {AgentStatus: herdr.StatusIdle}, {AgentStatus: herdr.StatusBlocked}}}
	if n := updHerdrWorking(snap); n != 1 {
		t.Errorf("working = %d", n)
	}
}

// The scheduled tick restarts into a downloaded update only with the
// option on, and only once nothing is running.
func TestUpdTickRestartsWhenIdle(t *testing.T) {
	prevUpd, prevRelaunch, prevIdle, prevCron, prevApp := aboutUpd, updRelaunch, updIdleTime, updCronJobs, updAppIdle
	defer func() {
		aboutUpd, updRelaunch, updIdleTime, updCronJobs, updAppIdle = prevUpd, prevRelaunch, prevIdle, prevCron, prevApp
	}()
	updFakeFeed(t, nil, nil) // upd_latest_test.go: nothing newer than the staged update
	// Other tests drive the windows; nobody uses this one.
	updAppIdle = func() time.Duration { return time.Hour }
	prevPath := cvLocalPath
	dir := t.TempDir()
	cvLocalPath = func() string { return dir + "/ls.json" }
	cvLocal.loaded = false
	defer func() { cvLocalPath = prevPath; cvLocal.loaded = false }()

	relaunched := 0
	updRelaunch = func() { relaunched++ }
	updIdleTime = func() (time.Duration, bool) { return time.Hour, true }
	cronDue := false
	updCronJobs = func(context.Context, *api.Client) ([]api.CronJob, error) {
		if cronDue {
			s := time.Now().Add(time.Minute).Format(time.RFC3339Nano)
			return []api.CronJob{{Enabled: true, NextRunAt: &s}}, nil
		}
		return nil, nil
	}

	a := New()
	a.client = api.NewClient("http://127.0.0.1:1")
	queue := make(chan func(), 16)
	a.post = func(fn func()) { queue <- fn }
	drain := func() {
		for {
			select {
			case fn := <-queue:
				fn()
			case <-time.After(200 * time.Millisecond):
				return
			}
		}
	}
	st := a.cvApp()
	now := time.Now()
	st.updSince = now.Add(-time.Hour)
	st.updLastTry = now // no check due this tick
	aboutUpd = aboutUpdate{status: "update-downloaded", version: "9.9.9"}

	// Option off: never.
	a.settingsTree = map[string]any{"general": map[string]any{}}
	st.updArmed = true
	a.updTick(now)
	drain()
	if relaunched != 0 || st.updArmed {
		t.Fatalf("restarted (%d) or stayed armed with the option off", relaunched)
	}

	a.settingsTree = map[string]any{"general": map[string]any{"autoRestartUpdates": true}}
	st.updArmed = true

	// A reply is running: wait.
	a.generating["t1"] = true
	a.updTick(now)
	drain()
	if relaunched != 0 {
		t.Fatal("restarted while a reply ran")
	}
	delete(a.generating, "t1")

	// Someone is typing: wait.
	updIdleTime = func() (time.Duration, bool) { return 10 * time.Second, true }
	a.updTick(now)
	drain()
	if relaunched != 0 {
		t.Fatal("restarted while the computer was in use")
	}
	updIdleTime = func() (time.Duration, bool) { return time.Hour, true }

	// Typing in Alma 10 seconds ago, the system's idle time unknown (a
	// Linux desktop): wait (Discord: Alex).
	updIdleTime = func() (time.Duration, bool) { return 0, false }
	updAppIdle = func() time.Duration { return 10 * time.Second }
	a.updTick(now)
	drain()
	if relaunched != 0 {
		t.Fatal("restarted while Alma was in use")
	}
	updAppIdle = func() time.Duration { return time.Hour }
	updIdleTime = func() (time.Duration, bool) { return time.Hour, true }

	// A scheduled task is due: wait.
	cronDue = true
	a.updTick(now)
	drain()
	if relaunched != 0 {
		t.Fatal("restarted with a scheduled task due")
	}
	cronDue = false

	// Nothing running: restart, once.
	a.updTick(now)
	drain()
	if relaunched != 1 || !aboutUpd.restarting {
		t.Fatalf("relaunched %d times, restarting %v", relaunched, aboutUpd.restarting)
	}
	a.updTick(now)
	drain()
	if relaunched != 1 {
		t.Fatalf("relaunched %d times", relaunched)
	}
}

// Daily: the scheduled time is when a downloaded update restarts; a tick
// between the slots leaves it waiting for the user.
func TestUpdTickDailyArmsAtTheSlot(t *testing.T) {
	prevUpd := aboutUpd
	defer func() { aboutUpd = prevUpd }()
	prevPath := cvLocalPath
	dir := t.TempDir()
	cvLocalPath = func() string { return dir + "/ls.json" }
	cvLocal.loaded = false
	defer func() { cvLocalPath = prevPath; cvLocal.loaded = false }()

	a := New()
	a.settingsTree = map[string]any{"general": map[string]any{"updateSchedule": "daily", "updateTime": "04:00", "autoRestartUpdates": true}}
	st := a.cvApp()
	st.updSched = updSchedDaily
	aboutUpd = aboutUpdate{status: "update-downloaded", restarting: true} // keeps updMaybeRestart from going on
	now := time.Date(2026, 11, 27, 14, 0, 0, 0, time.Local)
	st.updSince = now.Add(-time.Hour)
	updSetLastDaily(time.Date(2026, 11, 27, 4, 0, 5, 0, time.Local))
	a.updTick(now)
	if st.updArmed {
		t.Fatal("armed between the daily slots")
	}
	next := time.Date(2026, 11, 28, 4, 0, 0, 0, time.Local)
	a.updTick(next)
	if !st.updArmed {
		t.Fatal("not armed at the daily slot")
	}
	if got := updLastDaily(); got.Before(next) {
		t.Errorf("the slot's check was not recorded: %v", got)
	}
}

// Switching to daily makes the next slot the first daily check, not one
// that passed before the switch.
func TestUpdTickSwitchToDaily(t *testing.T) {
	prevPath := cvLocalPath
	dir := t.TempDir()
	cvLocalPath = func() string { return dir + "/ls.json" }
	cvLocal.loaded = false
	defer func() { cvLocalPath = prevPath; cvLocal.loaded = false }()
	prevUpd := aboutUpd
	defer func() { aboutUpd = prevUpd }()
	aboutUpd = aboutUpdate{status: "update-downloaded", restarting: true}

	a := New()
	st := a.cvApp()
	now := time.Date(2026, 11, 27, 14, 0, 0, 0, time.Local)
	st.updSince, st.updLastTry, st.updSched = now.Add(-time.Hour), now, updSchedAuto
	a.settingsTree = map[string]any{"general": map[string]any{"updateSchedule": "daily"}}
	a.updTick(now)
	if got := updNextCheck(a.updPrefs(), now, st.updSince, st.updLastTry, updLastDaily()); !got.Equal(time.Date(2026, 11, 28, 4, 0, 0, 0, time.Local)) {
		t.Errorf("next check after switching to daily at 14:00: %v", got)
	}
}

// TestUpdSettingsShots draws Settings → About with the update settings
// (Daily at 04:00, the automatic restart on, Advanced open), light and
// dark, into $ALMA_SETTINGS_SHOTS as about-updates-<mode>.png; without it
// the test only draws them.
func TestUpdSettingsShots(t *testing.T) {
	dir := os.Getenv("ALMA_SETTINGS_SHOTS")
	prevLang := i18n.Language()
	i18n.SetLanguage("en")
	defer i18n.SetLanguage(prevLang)
	prevEnabled, prevUpd, prevAdv := aboutUpdatesEnabled, aboutUpd, sAdvOpen["about"]
	aboutUpdatesEnabled = func() bool { return true }
	defer func() { aboutUpdatesEnabled, aboutUpd, sAdvOpen["about"] = prevEnabled, prevUpd, prevAdv }()
	sAdvOpen["about"] = true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	for _, shot := range []string{"light", "dark", "auto-light"} {
		mode := strings.TrimPrefix(shot, "auto-")
		a := New()
		a.client = api.NewClient(srv.URL)
		a.settingsTree = map[string]any{"general": map[string]any{"theme": mode}}
		a.themeSetting = mode
		a.showSettings("about", "")
		a.sw.set("general.updateSchedule", "daily")
		a.sw.set("general.updateTime", "04:00")
		a.sw.set("general.autoRestartUpdates", true)
		if shot != mode { // Every 30 minutes, at most 2 a day
			a.sw.set("general.updateSchedule", "auto")
			a.sw.set("general.maxUpdatesPerDay", 2)
		}
		tt := ui.NewTester(a.SettingsView, 980, 900)
		tt.SetScale(2)
		tt.SetDark(mode == "dark")
		for i := 0; i < 80; i++ {
			time.Sleep(2 * time.Millisecond)
			tt.Advance(8 * time.Millisecond)
			tt.Frame()
		}
		if dir == "" {
			continue
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, tt.Image()); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "about-updates-"+shot+".png"), buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// A limit on automatic updates a day: past it a downloaded update waits
// for tomorrow (Discord: Alex); the count is kept across launches.
func TestUpdMaxPerDay(t *testing.T) {
	prevUpd, prevRelaunch, prevIdle, prevCron, prevApp := aboutUpd, updRelaunch, updIdleTime, updCronJobs, updAppIdle
	defer func() {
		aboutUpd, updRelaunch, updIdleTime, updCronJobs, updAppIdle = prevUpd, prevRelaunch, prevIdle, prevCron, prevApp
	}()
	updFakeFeed(t, nil, nil) // upd_latest_test.go: nothing newer than the staged update
	updAppIdle = func() time.Duration { return time.Hour }
	prevPath := cvLocalPath
	dir := t.TempDir()
	cvLocalPath = func() string { return dir + "/ls.json" }
	cvLocal.loaded = false
	defer func() { cvLocalPath = prevPath; cvLocal.loaded = false }()

	for _, g := range []map[string]any{{"maxUpdatesPerDay": float64(2)}, {"maxUpdatesPerDay": 2}} {
		if pr := updPrefsOf(g); pr.maxPerDay != 2 {
			t.Errorf("maxPerDay of %v: %d", g, pr.maxPerDay)
		}
	}
	if pr := updPrefsOf(map[string]any{"maxUpdatesPerDay": float64(-3)}); pr.maxPerDay != 0 {
		t.Errorf("a negative limit: %d", pr.maxPerDay)
	}

	day := time.Date(2026, 12, 3, 9, 0, 0, 0, time.Local)
	pr := updPrefs{maxPerDay: 2}
	if updUsedUp(pr, day) {
		t.Fatal("used up before any restart")
	}
	updCountRestart(day)
	updCountRestart(day.Add(time.Hour))
	if !updUsedUp(pr, day.Add(2*time.Hour)) {
		t.Fatal("two restarts did not use up a limit of two")
	}
	if updUsedUp(updPrefs{}, day) {
		t.Fatal("no limit was used up")
	}
	if updUsedUp(pr, day.AddDate(0, 0, 1)) || updRestartsOn(day.AddDate(0, 0, 1)) != 0 {
		t.Fatal("yesterday's restarts counted today")
	}

	relaunched := 0
	updRelaunch = func() { relaunched++ }
	updIdleTime = func() (time.Duration, bool) { return time.Hour, true }
	updCronJobs = func(context.Context, *api.Client) ([]api.CronJob, error) { return nil, nil }
	a := New()
	a.client = api.NewClient("http://127.0.0.1:1")
	queue := make(chan func(), 16)
	a.post = func(fn func()) { queue <- fn }
	drain := func() {
		for {
			select {
			case fn := <-queue:
				fn()
			case <-time.After(200 * time.Millisecond):
				return
			}
		}
	}
	st := a.cvApp()
	now := time.Now()
	st.updSince, st.updLastTry = now.Add(-time.Hour), now
	aboutUpd = aboutUpdate{status: "update-downloaded", version: "9.9.9"}
	a.settingsTree = map[string]any{"general": map[string]any{"autoRestartUpdates": true, "maxUpdatesPerDay": float64(1)}}

	cvLocalSet(updRestartsKey, updDay(now)+" 1")
	st.updArmed = true
	a.updTick(now)
	drain()
	if relaunched != 0 {
		t.Fatal("restarted past today's limit")
	}

	// Used up, the background checks wait for tomorrow: nothing downloads
	// and no Restart button waits (Discord: Alex).
	on := updPrefs{autoRestart: true, maxPerDay: 1}
	if !updChecksPaused(on, now) {
		t.Fatal("checks not paused with today's restarts used up")
	}
	if updChecksPaused(on, now.AddDate(0, 0, 1)) {
		t.Fatal("checks still paused the next day")
	}
	if updChecksPaused(updPrefs{maxPerDay: 1}, now) {
		t.Fatal("checks paused without the automatic restart")
	}
	if updChecksPaused(updPrefs{autoRestart: true}, now) {
		t.Fatal("checks paused with no limit")
	}
	st.updLastTry = now.Add(-2 * cvUpdInterval) // a check is due
	a.updTick(now)
	drain()
	if !st.updLastTry.Equal(now.Add(-2 * cvUpdInterval)) {
		t.Fatal("a background check ran past today's limit")
	}
	st.updLastTry = now

	cvLocalSet(updRestartsKey, "")
	a.updTick(now)
	drain()
	if relaunched != 1 || updRestartsOn(time.Now()) != 1 {
		t.Fatalf("relaunched %d, counted %d", relaunched, updRestartsOn(time.Now()))
	}
}

// Every few hours checks 15s after launch, then the chosen gap after each
// check; unset it is 4 hours, and a gap out of range is held to 1–24
// (Discord: Alex).
func TestUpdNextCheckEveryFewHours(t *testing.T) {
	started := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	pr := updPrefsOf(map[string]any{"updateSchedule": "hours"})
	if pr.schedule != updSchedHours || pr.everyHours() != 4 {
		t.Fatalf("unset gap: %+v (%d h)", pr, pr.everyHours())
	}
	if got := updNextCheck(pr, started, started, time.Time{}, time.Time{}); !got.Equal(started.Add(15 * time.Second)) {
		t.Errorf("first check at %v, want 15s after launch", got)
	}
	last := started.Add(15 * time.Second)
	if got := updNextCheck(pr, last.Add(time.Minute), started, last, time.Time{}); !got.Equal(last.Add(4 * time.Hour)) {
		t.Errorf("next check at %v, want 4 hours after the last", got)
	}
	pr = updPrefsOf(map[string]any{"updateSchedule": "hours", "updateEveryHours": float64(12)})
	if got := updNextCheck(pr, last.Add(time.Minute), started, last, time.Time{}); !got.Equal(last.Add(12 * time.Hour)) {
		t.Errorf("12h: next check at %v", got)
	}
	if pr := updPrefsOf(map[string]any{"updateSchedule": "hours", "updateEveryHours": float64(99)}); pr.everyHours() != 24 {
		t.Errorf("99h held to %d", pr.everyHours())
	}
	opts := updHoursOpts(5)
	if opts[len(opts)-1].value != "5" {
		t.Errorf("a gap set elsewhere is not listed: %+v", opts)
	}
}
