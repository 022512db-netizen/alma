package app

import (
	"context"
	"log"
	"sync"
	"time"

	"github.com/yetone/alma/desktop-native/internal/nupdate"
)

// Restart into the newest (X: @0xjingwei). Alma ships many releases a
// day, and once the background check had staged one it never looked
// again: Restart swapped in that version, the relaunched app found the
// next one, downloaded ~250 MB again and asked for another restart, so
// it never caught up. Now:
//
//   - a staged update doesn't stop the background checks. A newer version
//     downloads beside it (with general.autoDownloadUpdates, and not on a
//     metered network, as a2AutoDownload) and supersedes it once staged
//     (nupdate/hd1_supersede.go). Until then the status stays
//     update-downloaded with the staged version: the badge, the dialog, a
//     quit and a restart all still install that one;
//   - the automatic restart looks at the feed first, for at most
//     updRestartCheck. Something newer than the staged update downloads
//     first, as the background check would, and the restart goes into it.
//     A look that fails or takes too long restarts into the staged update,
//     and so does a download that fails; Later in the Software Update
//     dialog calls the wait off and lets the download go on;
//   - Restart to update pressed by the user (the dialog, the About page,
//     `alma update install`, a paired phone) restarts at once into the
//     staged update. It used to look first too, and with a release every
//     half hour the press was answered by another download nearly every
//     time (Discord: 光明).

// Seams for the tests.
var (
	// updRestartCheck bounds the automatic restart's look at the feed: a
	// slow network never holds the restart longer than this.
	updRestartCheck = 5 * time.Second
	updFeedCheck    = pkgCheck
	updMetered      = nm1Metered
)

// updNewer reports whether up is newer than the staged version. With the
// staged version unknown nothing is.
func updNewer(up *pkgUpdate, staged string) bool {
	return up != nil && up.Version != "" && staged != "" && nupdate.Compare(up.Version, staged) > 0
}

// updAutoDownloadFn reads general.autoDownloadUpdates (unset is on) on the
// UI goroutine; the func it returns may read the settings row of a
// client-only process (gd1_launch.go), so it is called off it.
func (a *App) updAutoDownloadFn() func() bool {
	if a.settingsTree == nil && a.gd1IsClientOnly() {
		return gd1AutoDownload
	}
	auto := true // ux_autoupd.go: unset is on
	if g, ok := a.settingsTree["general"].(map[string]any); ok {
		auto = uxAutoDownload(g["autoDownloadUpdates"])
	}
	return func() bool { return auto }
}

// updProgressFn is the download's progress callback: aboutUpd's bytes and
// speed, at most every 100ms, set on the UI goroutine.
func (a *App) updProgressFn() func(done, total int64) {
	u := &aboutUpd
	var mu sync.Mutex
	last := time.Time{}
	return func(done, total int64) {
		mu.Lock()
		defer mu.Unlock()
		now := time.Now()
		if now.Sub(last) < 100*time.Millisecond && done < total {
			return
		}
		last = now
		a.update(func() {
			if dt := now.Sub(u.sampleAt).Seconds(); dt >= 0.5 {
				u.bps = float64(done-u.sampleBytes) / dt
				u.sampleAt, u.sampleBytes = now, done
			}
			u.transferred, u.total = done, total
		})
	}
}

// updSupersedeAuto is a background check's find while an update is
// staged: something newer downloads over it, unless the network is
// metered, where it waits for a check on another network or the restart.
func (a *App) updSupersedeAuto(up *pkgUpdate) {
	if !updNewer(up, aboutUpd.version) || aboutUpd.next != nil || updChecksPaused(a.updPrefs(), time.Now()) {
		return
	}
	go func() {
		metered := updMetered()
		a.update(func() {
			if metered {
				log.Printf("updater: metered or low-data network, %s waits", up.Version)
				return
			}
			if updChecksPaused(a.updPrefs(), time.Now()) {
				return
			}
			a.updSupersede(up, nil)
		})
	}()
}

// updSupersede downloads up while the staged update stays what is shown
// and installed, and swaps up in as the staged one when it is. then, when
// set, is a restart waiting for it, which goes either way: into up once
// staged, else into the update staged before. On the UI goroutine.
func (a *App) updSupersede(up *pkgUpdate, then func()) {
	u := &aboutUpd
	if u.status != "update-downloaded" || u.next != nil || !updNewer(up, u.version) {
		if then != nil {
			then()
		}
		return
	}
	u.next, u.afterNext = up, then
	u.transferred, u.total, u.bps = 0, 0, 0
	u.sampleAt, u.sampleBytes = time.Now(), 0
	staged := u.version
	log.Printf("updater: %s is out; downloading it over the staged %s", up.Version, staged)
	progress := a.updProgressFn()
	go func() {
		err := up.Install(context.Background(), progress)
		a.update(func() {
			then := u.afterNext
			u.next, u.afterNext = nil, nil
			switch {
			case err != nil:
				log.Printf("updater: %s did not download (%v); %s stays staged", up.Version, err, staged)
				u.nextFailed = up.Version
			case u.status == "update-downloaded":
				u.version, u.pending, u.nextFailed = up.Version, up, ""
			}
			if then != nil {
				then()
				return
			}
			if err == nil {
				// upd_schedule.go: an automatic restart, when on, now waits
				// for this one. No "ready" notice: one went out for the
				// update this replaces, and the badge already asks.
				a.updOnBgDownloaded()
			}
		})
	}()
}

// updRestartNow is Restart to update pressed by the user: relaunch, into
// the update that is staged. A newer one still downloading is left (nupdate
// drops what stages after the quit was marked). On the UI goroutine.
func (a *App) updRestartNow(relaunch func()) {
	u := &aboutUpd
	u.restarting, u.afterNext = true, nil
	if u.next != nil {
		log.Printf("updater: restarting into %s; %s is still downloading", u.version, u.next.Version)
	}
	relaunch()
}

// updRestartLatest is the automatic restart with a staged update: a quick
// look at the feed, then relaunch, into something newer when there is. It
// downloads only as the background check would, and not a version whose
// download just failed. On the UI goroutine.
func (a *App) updRestartLatest(relaunch func()) {
	u := &aboutUpd
	u.restarting = true
	if u.next != nil {
		// A newer one is downloading already: the restart waits for it.
		u.afterNext = relaunch
		return
	}
	if u.restartCheck {
		return
	}
	u.restartCheck = true
	autoOn := a.updAutoDownloadFn()
	ctx := a.ctx
	go func() {
		cctx, cancel := context.WithTimeout(ctx, updRestartCheck)
		up, err := updFeedCheck(cctx)
		cancel()
		may := err == nil && up != nil && autoOn() && !updMetered()
		a.update(func() {
			u.restartCheck = false
			if !u.restarting {
				return // Later: the restart was called off
			}
			if err != nil {
				log.Printf("updater: restarting into %s without a fresh look at the feed: %v", u.version, err)
			}
			if may && (up.Version == u.nextFailed || updUsedUp(a.updPrefs(), time.Now())) {
				may = false
			}
			if may && u.status == "update-downloaded" && u.next == nil && updNewer(up, u.version) {
				a.updSupersede(up, relaunch)
				return
			}
			relaunch()
		})
	}()
}

// updRestartWaiting reports whether a restart waits for the feed or for a
// newer download (updRestartLatest).
func updRestartWaiting(u *aboutUpdate) bool {
	return u.restarting && (u.restartCheck || u.afterNext != nil)
}

// updCallOffRestart is Later while the restart waits: no restart, and a
// newer download goes on in the background.
func updCallOffRestart() {
	u := &aboutUpd
	if updRestartWaiting(u) {
		u.restarting, u.afterNext = false, nil
	}
}
