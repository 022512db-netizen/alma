package app

import (
	"context"
	"encoding/json"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// When updates come (Discord: Alex). Alma ships several releases a day, so
// a check every 30 minutes meant a new "ready to restart" most hours.
// Settings → About now says when the background checks run, and whether
// a downloaded update restarts Alma by itself:
//
//   - general.updateSchedule: "auto" (unset: 15s after launch, then every
//     30 minutes, as before), "daily" (once a day at general.updateTime,
//     or at the first launch after a slot Alma was not running for),
//     "hours" (every general.updateEveryHours hours, 1 to 24, default 4:
//     15s after launch, then that long after each check; Discord: Alex),
//     "manual" (no background checks). Check for Updates on the About
//     page, the command palette, `alma update` and the phone check
//     whatever the schedule;
//   - general.updateTime: "HH:MM", local time, default 04:00;
//   - general.autoRestartUpdates: off (unset) keeps the update waiting for
//     Restart, or for the next quit, which installs it
//     (ge1_update_onquit.go). On, the scheduled check restarts Alma into a
//     downloaded update, once nothing would be cut off: no reply running
//     (a scheduled task runs as one), no scheduled task due within two
//     minutes, no herdr agent at work on this computer, and nobody at the
//     keyboard for three minutes, and nothing done in Alma's own windows
//     (typing, clicking, scrolling, moving the pointer) for 30 seconds,
//     which Alma counts itself, so it holds on a Linux desktop that
//     doesn't tell its idle time (Discord: Alex). Until then it keeps
//     waiting.
//   - general.maxUpdatesPerDay: how many automatic restarts a day may make
//     (0 or unset: no limit), so Every 30 minutes with the automatic
//     restart installs whenever Alma is idle, without a fixed time, but
//     not every release of a busy day (Discord: Alex). Past the limit the
//     background checks stop for the day, so nothing downloads and no
//     Restart button waits in the corner (Discord: Alex); tomorrow they
//     start again. Check for Updates still checks when asked.

const (
	updSchedAuto   = "auto"
	updSchedDaily  = "daily"
	updSchedManual = "manual"
	updSchedHours  = "hours"

	updDefaultTime = "04:00"
	// updDefaultHours is Every few hours' gap with general.updateEveryHours
	// unset.
	updDefaultHours = 4

	// updTickEvery is how often the schedule is looked at.
	updTickEvery = 15 * time.Second
	// updRetry is how long a daily check that got no answer waits to try
	// again.
	updRetry = 30 * time.Minute
	// updIdleInput is how long nobody may have touched the computer
	// before an automatic restart.
	updIdleInput = 3 * time.Minute
	// updIdleApp is how long Alma's own windows must have had no input
	// (a key, typing, the pointer) before an automatic restart: counted
	// by Alma itself, so it holds where the system's idle time is unknown
	// (Discord: Alex, Linux).
	updIdleApp = 30 * time.Second
	// updCronMargin keeps the restart away from a scheduled task's run.
	updCronMargin = 2 * time.Minute
)

// updPrefs are the update settings.
type updPrefs struct {
	schedule    string // auto, daily or manual
	at          string // HH:MM
	autoRestart bool
	maxPerDay   int // automatic restarts a day; 0: no limit
	hours       int // Every few hours' gap as set; 0: unset (updDefaultHours)
}

// everyHours is Every few hours' gap in hours.
func (pr updPrefs) everyHours() int {
	if pr.hours <= 0 {
		return updDefaultHours
	}
	return pr.hours
}

// updPrefsOf reads them from the settings' general section; anything
// unset or unknown keeps what Alma did before.
func updPrefsOf(g map[string]any) updPrefs {
	pr := updPrefs{schedule: updSchedAuto, at: updDefaultTime}
	if g == nil {
		return pr
	}
	switch s, _ := g["updateSchedule"].(string); s {
	case updSchedDaily, updSchedManual, updSchedHours:
		pr.schedule = s
	}
	switch n := g["updateEveryHours"].(type) {
	case float64:
		pr.hours = int(n)
	case int:
		pr.hours = n
	}
	pr.hours = min(max(pr.hours, 0), 24)
	if s, _ := g["updateTime"].(string); s != "" {
		h, m := updParseTime(s)
		pr.at = updFormatTime(h, m)
	}
	pr.autoRestart, _ = g["autoRestartUpdates"].(bool)
	switch n := g["maxUpdatesPerDay"].(type) {
	case float64:
		pr.maxPerDay = int(n)
	case int:
		pr.maxPerDay = n
	}
	if pr.maxPerDay < 0 {
		pr.maxPerDay = 0
	}
	return pr
}

// updParseTime reads "HH:MM"; anything else is 04:00.
func updParseTime(s string) (h, m int) {
	hs, ms, ok := strings.Cut(strings.TrimSpace(s), ":")
	h, herr := strconv.Atoi(hs)
	m, merr := strconv.Atoi(ms)
	if !ok || herr != nil || merr != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return 4, 0
	}
	return h, m
}

func updFormatTime(h, m int) string {
	return strconv.Itoa(h/10) + strconv.Itoa(h%10) + ":" + strconv.Itoa(m/10) + strconv.Itoa(m%10)
}

// updSlot is the latest time of day at that is not after now.
func updSlot(at string, now time.Time) time.Time {
	h, m := updParseTime(at)
	t := time.Date(now.Year(), now.Month(), now.Day(), h, m, 0, 0, now.Location())
	if t.After(now) {
		t = time.Date(now.Year(), now.Month(), now.Day()-1, h, m, 0, 0, now.Location())
	}
	return t
}

// updNextCheck is when the next background check is due; zero when none
// is (manual). started is when the checks started, lastTry the last
// background check of this run (zero: none yet), lastDaily the last daily
// check that got an answer (kept across launches).
func updNextCheck(pr updPrefs, now, started, lastTry, lastDaily time.Time) time.Time {
	switch pr.schedule {
	case updSchedManual:
		return time.Time{}
	case updSchedDaily:
		slot := updSlot(pr.at, now)
		if !lastDaily.Before(slot) {
			h, m := updParseTime(pr.at)
			return time.Date(slot.Year(), slot.Month(), slot.Day()+1, h, m, 0, 0, slot.Location())
		}
		// The slot is due (or was missed while Alma wasn't running): off
		// the launch's busy first seconds, and not again within updRetry of
		// a try that got no answer.
		t := slot
		if first := started.Add(cvUpdFirstCheck); first.After(t) {
			t = first
		}
		if !lastTry.IsZero() {
			if retry := lastTry.Add(updRetry); retry.After(t) {
				t = retry
			}
		}
		return t
	}
	if lastTry.IsZero() {
		return started.Add(cvUpdFirstCheck)
	}
	if pr.schedule == updSchedHours {
		return lastTry.Add(time.Duration(pr.everyHours()) * time.Hour)
	}
	return lastTry.Add(cvUpdInterval)
}

// updBusy is what an automatic restart would cut off.
type updBusy struct {
	generating   int  // replies running, scheduled tasks' included
	cronSoon     bool // a scheduled task due within updCronMargin
	herdrWorking int  // herdr agents at work on this computer
	inputIdle    time.Duration
	inputKnown   bool
	appUsed      bool // input in Alma's windows within updIdleApp
}

// updCanRestart reports whether an automatic restart may go now, and if
// not, what it waits for.
func updCanRestart(b updBusy) (bool, string) {
	switch {
	case b.generating > 0:
		return false, "a reply is running"
	case b.cronSoon:
		return false, "a scheduled task is due"
	case b.herdrWorking > 0:
		return false, "an agent is working"
	case b.appUsed:
		return false, "Alma is in use"
	case b.inputKnown && b.inputIdle < updIdleInput:
		return false, "the computer is in use"
	}
	return true, ""
}

// updCronSoon reports whether an enabled scheduled task runs within
// updCronMargin of now (either side: one just due may be starting).
func updCronSoon(jobs []api.CronJob, now time.Time) bool {
	for _, j := range jobs {
		if !j.Enabled || j.NextRunAt == nil {
			continue
		}
		t, err := time.Parse(time.RFC3339Nano, *j.NextRunAt)
		if err != nil {
			continue
		}
		if d := t.Sub(now); d > -updCronMargin && d < updCronMargin {
			return true
		}
	}
	return false
}

// updHerdrWorking counts the panes whose agent is at work in snap.
func updHerdrWorking(snap herdr.Snapshot) int {
	n := 0
	for _, p := range snap.Panes {
		if p.AgentStatus == herdr.StatusWorking {
			n++
		}
	}
	return n
}

// ---- the last daily check, across launches ----

const updLastDailyKey = "alma-update-last-daily-check"

func updLastDaily() time.Time {
	v, _ := cvLocalGet(updLastDailyKey)
	ms, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return time.Time{}
	}
	return time.UnixMilli(ms)
}

func updSetLastDaily(t time.Time) {
	cvLocalSet(updLastDailyKey, strconv.FormatInt(t.UnixMilli(), 10))
}

// ---- automatic restarts today, across launches ----

const updRestartsKey = "alma-update-auto-restarts"

func updDay(t time.Time) string { return t.Format("2006-01-02") }

// updRestartsOn is how many automatic restarts were made on now's day.
func updRestartsOn(now time.Time) int {
	v, _ := cvLocalGet(updRestartsKey)
	day, n, ok := strings.Cut(v, " ")
	if !ok || day != updDay(now) {
		return 0
	}
	c, _ := strconv.Atoi(n)
	return c
}

func updCountRestart(now time.Time) {
	cvLocalSet(updRestartsKey, updDay(now)+" "+strconv.Itoa(updRestartsOn(now)+1))
	LocalFlush() // counted before the restart it counts
}

// updUsedUp reports whether today's automatic restarts are used up.
func updUsedUp(pr updPrefs, now time.Time) bool {
	return pr.maxPerDay > 0 && updRestartsOn(now) >= pr.maxPerDay
}

// updChecksPaused reports whether the background checks wait for
// tomorrow: the automatic restarts they would end in are used up today.
func updChecksPaused(pr updPrefs, now time.Time) bool {
	return pr.autoRestart && pr.schedule != updSchedManual && updUsedUp(pr, now)
}

// ---- the app's side ----

// Seams for the tests.
var (
	updRelaunch = func() {
		lcNoteQuit("update-install:auto", nil) // the first reason wins over pkgRelaunch's
		pkgRelaunch()
	}
	// Not fa6IdleTime: a Linux desktop that does not tell its idle time
	// says 0 there, which held the restart back for good as "the computer
	// is in use" (Discord: Alex, Linux). Unknown, it doesn't wait for it.
	updIdleTime = func() (time.Duration, bool) {
		if !mygo.App.IsReady() {
			return 0, false
		}
		return mygo.Power.IdleTimeKnown()
	}
	// updAppIdle is how long since the last input in Alma's windows;
	// none yet counts as long idle.
	updAppIdle = func() time.Duration {
		t := ui.LastInput()
		if t.IsZero() {
			return 24 * time.Hour
		}
		return time.Since(t)
	}
	updCronJobs  = func(ctx context.Context, c *api.Client) ([]api.CronJob, error) { return c.CronJobs(ctx) }
	updDirectMu  sync.Mutex
	updDirect    updPrefs
	updDirectAt  time.Time
	updDirectTTL = 5 * time.Minute
)

// updPrefs reads the update settings: the settings tree, or in a
// client-only process (no backend) the settings row.
func (a *App) updPrefs() updPrefs {
	if a.settingsTree == nil && a.gd1IsClientOnly() {
		updDirectMu.Lock()
		defer updDirectMu.Unlock()
		if updDirectAt.IsZero() || time.Since(updDirectAt) > updDirectTTL {
			var data struct {
				General map[string]any `json:"general"`
			}
			if js := gd1ReadDirect(); js != "" {
				_ = json.Unmarshal([]byte(js), &data)
			}
			updDirect, updDirectAt = updPrefsOf(data.General), time.Now()
		}
		return updDirect
	}
	g, _ := a.settingsTree["general"].(map[string]any)
	return updPrefsOf(g)
}

// updTick runs every updTickEvery on the UI goroutine once the automatic
// checks started (cvUpdaterStart): the check when it is due, then the
// automatic restart when one waits.
func (a *App) updTick(now time.Time) {
	st := a.cvApp()
	if a.settingsTree == nil && !a.gd1IsClientOnly() && a.backendErr == "" && a.settingsLoadErr == "" {
		// Wait for settings to finish loading before scheduling background
		// checks so manual/daily/maxUpdatesPerDay caps are never bypassed.
		return
	}
	pr := a.updPrefs()
	if pr.schedule != st.updSched {
		// Switched to daily here: the first daily check is the next slot,
		// not one that passed before the switch.
		if pr.schedule == updSchedDaily && st.updSched != "" {
			updSetLastDaily(now)
		}
		st.updSched = pr.schedule
	}
	next := updNextCheck(pr, now, st.updSince, st.updLastTry, updLastDaily())
	if updChecksPaused(pr, now) {
		next = time.Time{}
	}
	if !next.IsZero() && !now.Add(time.Second).Before(next) {
		st.updLastTry = now
		daily := pr.schedule == updSchedDaily
		a.cvUpdaterCheck(func(answered bool) {
			if answered && daily {
				updSetLastDaily(now)
			}
		})
		// The scheduled time is when a downloaded update restarts.
		if aboutUpd.status == "update-downloaded" {
			st.updArmed = true
		}
	}
	if !pr.autoRestart || pr.schedule == updSchedManual {
		st.updArmed = false
		return
	}
	if st.updArmed {
		a.updMaybeRestart()
	}
}

// updOnBgDownloaded runs when a download the background check started
// is staged: true when an automatic restart now waits for it, so no
// "restart to finish" notice is needed.
func (a *App) updOnBgDownloaded() bool {
	pr := a.updPrefs()
	if !pr.autoRestart || pr.schedule == updSchedManual {
		return false
	}
	if updUsedUp(pr, time.Now()) {
		return true
	}
	a.cvApp().updArmed = true
	return true
}

// updBusyNow is what is running here now; the scheduled tasks are asked
// for separately (updMaybeRestart).
func (a *App) updBusyNow() updBusy {
	b := updBusy{generating: len(a.generating)}
	if a.hds.reg != nil {
		if s := a.hds.reg.Running(herdr.LocalHostID); s != nil {
			b.herdrWorking = updHerdrWorking(s.State().Snapshot)
		}
	}
	b.inputIdle, b.inputKnown = updIdleTime()
	b.appUsed = updAppIdle() < updIdleApp
	return b
}

// updMaybeRestart restarts into the downloaded update when nothing would
// be cut off.
func (a *App) updMaybeRestart() {
	st := a.cvApp()
	u := &aboutUpd
	if u.status != "update-downloaded" || u.restarting || st.updAsking {
		return
	}
	if updUsedUp(a.updPrefs(), time.Now()) {
		if why := "today's automatic updates are used up"; why != st.updWaitWhy {
			log.Printf("updater: automatic restart into %s waits: %s", u.version, why)
			st.updWaitWhy = why
		}
		return
	}
	ok, why := updCanRestart(a.updBusyNow())
	if !ok {
		if why != st.updWaitWhy {
			log.Printf("updater: automatic restart into %s waits: %s", u.version, why)
			st.updWaitWhy = why
		}
		return
	}
	client := a.client
	st.updAsking = true
	go func() {
		soon := false
		if client != nil {
			ctx, cancel := context.WithTimeout(a.ctx, 10*time.Second)
			jobs, err := updCronJobs(ctx, client)
			cancel()
			soon = err == nil && updCronSoon(jobs, time.Now())
		}
		a.update(func() {
			st.updAsking = false
			b := a.updBusyNow()
			b.cronSoon = soon
			if ok, why := updCanRestart(b); !ok {
				if why != st.updWaitWhy {
					log.Printf("updater: automatic restart into %s waits: %s", u.version, why)
					st.updWaitWhy = why
				}
				return
			}
			if u.status != "update-downloaded" || u.restarting {
				return
			}
			if updUsedUp(a.updPrefs(), time.Now()) {
				return
			}
			log.Printf("updater: restarting into %s (automatic, nothing running)", u.version)
			st.updArmed = false
			// upd_latest.go: into the newest. A look at the feed and a
			// download take a while, so whether anything would be cut off
			// is asked again just before.
			a.updRestartLatest(func() {
				ok, why := updCanRestart(a.updBusyNow())
				if ok && updUsedUp(a.updPrefs(), time.Now()) {
					ok, why = false, "today's automatic updates are used up"
				}
				if !ok {
					log.Printf("updater: automatic restart into %s waits: %s", u.version, why)
					u.restarting, st.updArmed = false, true
					return
				}
				a.updSaveRestore()
				updCountRestart(time.Now())
				updRelaunch()
			})
		})
	}()
}
