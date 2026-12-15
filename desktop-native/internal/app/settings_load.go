package app

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// Settings loading resilience (Discord: kenton):
//
// Previously, GET /api/settings ran once on /ws/threads connect (and on
// settings_updated broadcasts) with no retry. If startup hit a transient
// 503 ("Alma server is starting"), network error, or context cancellation,
// a.settingsTree stayed nil forever and opening, switching sections in, or
// closing & reopening the Settings window stayed stuck on "Loading settings…".
//
// Here:
//   - Transient 503/5xx/429/network errors retry automatically with bounded
//     backoff; non-retryable or exhausted failures clear settingsLoading and
//     record settingsLoadErr so the Settings window shows a Retry UI.
//   - Opening or reopening Settings, switching sections, or clicking Retry
//     immediately wakes any retry wait or starts a fresh load.
//   - Companion calls (GET /api/tool-model) run asynchronously after
//     a.settingsTree is committed, so a failing secondary endpoint never
//     locks the Settings window on "Loading settings…".

// Seams for unit tests.
var (
	settingsAttemptTimeout = 15 * time.Second
	settingsLoadBackoffs   = []time.Duration{
		500 * time.Millisecond,
		1 * time.Second,
		2 * time.Second,
		4 * time.Second,
		8 * time.Second,
	}
)

// settingsShouldRetry reports whether a GET /api/settings failure is transient
// and worth automatically retrying.
func settingsShouldRetry(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) {
		return false
	}
	var ae *api.Error
	if errors.As(err, &ae) {
		return ae.Status == http.StatusServiceUnavailable ||
			ae.Status == http.StatusBadGateway ||
			ae.Status == http.StatusGatewayTimeout ||
			ae.Status == http.StatusTooManyRequests ||
			ae.Status >= 500
	}
	return true
}

// beginSettingsLoad advances settingsFetchSeq, cancels any prior in-flight or
// sleeping settings load, and returns the new sequence, cancellable context,
// cancel func, and retry-wake channel.
func (a *App) beginSettingsLoad() (uint64, context.Context, context.CancelFunc, <-chan struct{}) {
	seq := a.settingsFetchSeq.Add(1)
	parent := a.ctx
	if parent == nil {
		parent = context.Background()
	}
	reqCtx, cancel := context.WithCancel(parent)
	wake := make(chan struct{}, 1)
	a.settingsLoadMu.Lock()
	prev := a.settingsLoadCancel
	a.settingsLoadCancel = cancel
	a.settingsLoadWake = wake
	a.settingsLoadMu.Unlock()
	if prev != nil {
		prev()
	}
	return seq, reqCtx, cancel, wake
}

// clearSettingsLoadHandle releases the active-load hooks for seq once the UI
// thread has applied seq's outcome (or on cancellation).
func (a *App) clearSettingsLoadHandle(seq uint64) {
	a.settingsLoadMu.Lock()
	if a.settingsFetchSeq.Load() == seq {
		a.settingsLoadCancel = nil
		a.settingsLoadWake = nil
	}
	a.settingsLoadMu.Unlock()
}

// settingsLoadActive reports whether a settings load has been started and has
// not yet delivered its outcome to the UI thread.
func (a *App) settingsLoadActive() bool {
	a.settingsLoadMu.Lock()
	active := a.settingsLoadCancel != nil
	a.settingsLoadMu.Unlock()
	return active
}

// cancelSettingsLoad cancels any in-flight or sleeping settings load without
// starting a new one (e.g. when switching clients in Connect).
func (a *App) cancelSettingsLoad() {
	a.settingsFetchSeq.Add(1)
	a.settingsLoadMu.Lock()
	prev := a.settingsLoadCancel
	a.settingsLoadCancel = nil
	a.settingsLoadWake = nil
	a.settingsLoadMu.Unlock()
	if prev != nil {
		prev()
	}
}

// wakeSettingsLoad wakes an active retry backoff timer immediately.
// Reports whether an active settings load was registered.
func (a *App) wakeSettingsLoad() bool {
	a.settingsLoadMu.Lock()
	wake := a.settingsLoadWake
	a.settingsLoadMu.Unlock()
	if wake == nil {
		return false
	}
	select {
	case wake <- struct{}{}:
	default:
	}
	return true
}

// fetchSettingsWithRetry calls GET /api/settings, automatically retrying
// transient failures with bounded backoff while reqCtx is alive and seq is
// still current. onFirstErr (if non-nil) runs once after the initial failure.
func (a *App) fetchSettingsWithRetry(
	reqCtx context.Context,
	wake <-chan struct{},
	c *api.Client,
	seq uint64,
	logPrefix string,
	onFirstErr func(),
) (map[string]json.RawMessage, error) {
	var lastErr error
	for attempt := 0; ; attempt++ {
		if reqCtx.Err() != nil || a.settingsFetchSeq.Load() != seq {
			if lastErr != nil {
				return nil, lastErr
			}
			return nil, context.Canceled
		}
		attemptCtx, attemptCancel := context.WithTimeout(reqCtx, settingsAttemptTimeout)
		s, err := c.Settings(attemptCtx)
		attemptCancel()
		if err == nil {
			return s, nil
		}
		lastErr = err
		log.Printf("%s: %v", logPrefix, err)
		if attempt == 0 && onFirstErr != nil {
			onFirstErr()
		}
		if reqCtx.Err() != nil || a.settingsFetchSeq.Load() != seq {
			return nil, err
		}
		if !settingsShouldRetry(err) || attempt >= len(settingsLoadBackoffs) {
			return nil, err
		}
		timer := time.NewTimer(settingsLoadBackoffs[attempt])
		select {
		case <-timer.C:
		case <-wake:
			timer.Stop()
		case <-reqCtx.Done():
			timer.Stop()
			return nil, err
		}
	}
}

// ensureSettingsLoaded runs on the UI thread when the Settings window has no
// loaded tree yet. With force=false it wakes an in-flight retry backoff (or
// starts a fresh load if none is active); with force=true (window reopen or
// Retry button) it cancels any stale attempt and starts a fresh load right away.
func (a *App) ensureSettingsLoaded(force bool) {
	if a.swTree() != nil || a.client == nil {
		return
	}
	if (a.settingsLoading || a.settingsLoadActive()) && !force {
		if a.wakeSettingsLoad() {
			return
		}
		// Self-heal if settingsLoading was somehow left set without an active load.
	}
	seq, reqCtx, cancel, wake := a.beginSettingsLoad()
	a.settingsLoading = true
	a.settingsLoadErr = ""
	if a.sw.win != nil {
		a.sw.win.Invalidate()
	}
	c := a.client
	if a.rc.parent != nil {
		go a.rcLoadSettingsRun(c, seq, reqCtx, cancel, wake)
		return
	}
	go a.loadSettingsRun(c, seq, reqCtx, cancel, wake)
}

// startRcSettingsLoad starts a fresh remote-host settings fetch from the UI
// thread (used when opening a remote host's Settings window).
func (a *App) startRcSettingsLoad() {
	if a.client == nil {
		return
	}
	seq, reqCtx, cancel, wake := a.beginSettingsLoad()
	if a.rc.settings == nil {
		a.settingsLoading = true
		a.settingsLoadErr = ""
		if a.sw.win != nil {
			a.sw.win.Invalidate()
		}
	}
	go a.rcLoadSettingsRun(a.client, seq, reqCtx, cancel, wake)
}

// loadToolModel fetches the resolved tool model asynchronously after
// a.settingsTree is already committed, so a slow or failing /api/tool-model
// call cannot delay or block the Settings window.
func (a *App) loadToolModel(c *api.Client, seq uint64) {
	parent := a.ctx
	if parent == nil {
		parent = context.Background()
	}
	tm, err := c.ToolModel(parent)
	if err != nil {
		return
	}
	a.update(func() {
		if a.client != nil && a.client != c || a.settingsFetchSeq.Load() != seq {
			return
		}
		a.toolModel, a.toolModelKnown = tm, true
	})
}
