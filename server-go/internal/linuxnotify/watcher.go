package linuxnotify

import (
	"context"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/macnotify"
)

type dedupeKey struct {
	bundleID string
	title    string
	body     string
}

type pendingItem struct {
	notif      macnotify.Notification
	replacesID uint32
	notifID    string
	sender     string
}

// Watcher monitors Linux desktop notifications over D-Bus and delivers
// batched per-app notifications to the personal agent.
//
// Invariant: Enabled, Muted, OnBatch, OnStatus, and OnSeen are never called
// while holding w.mu (they may call back into Info()).
type Watcher struct {
	Enabled      func() bool
	Muted        func() []string
	OnBatch      func(macnotify.Batch)
	OnStatus     func(status string)
	OnSeen       func()
	Connect      func(ctx context.Context) (MonitorConn, error) // nil: Connect
	GOOS         string                                         // "": runtime.GOOS
	BatchWindow  time.Duration                                  // 0: DefaultBatchWindow
	DedupeWindow time.Duration                                  // 0: DefaultDedupeWindow
	PollInterval time.Duration                                  // 0: DefaultPollInterval
	ReconnectMin time.Duration                                  // 0: DefaultReconnectMin
	ReconnectMax time.Duration                                  // 0: DefaultReconnectMax
	Now          func() time.Time                               // nil: time.Now
	// SeenFile keeps SeenApps across restarts ("": memory only): D-Bus has
	// no history, so without it every restart empties the settings list.
	SeenFile string

	mu           sync.Mutex
	status       string
	err          string
	seen         map[string]*macnotify.SeenApp
	order        []string
	seenLoaded   bool
	started      bool
	runCtx       context.Context
	pokeCh       chan struct{}
	checkWaiters []chan struct{}

	// Owned by the Run goroutine.
	seq     int64
	pending []pendingItem
	dedupe  map[dedupeKey]time.Time
	// seenDirty: seen changed since savedAt.
	seenDirty bool
	savedAt   time.Time
}

func (w *Watcher) goos() string {
	if w.GOOS != "" {
		return w.GOOS
	}
	return runtime.GOOS
}

func (w *Watcher) now() time.Time {
	if w.Now != nil {
		return w.Now()
	}
	return time.Now()
}

func (w *Watcher) batchWindow() time.Duration {
	if w.BatchWindow > 0 {
		return w.BatchWindow
	}
	return DefaultBatchWindow
}

func (w *Watcher) dedupeWindow() time.Duration {
	if w.DedupeWindow > 0 {
		return w.DedupeWindow
	}
	return DefaultDedupeWindow
}

func (w *Watcher) pollInterval() time.Duration {
	if w.PollInterval > 0 {
		return w.PollInterval
	}
	return DefaultPollInterval
}

func (w *Watcher) reconnectBounds() (minD, maxD time.Duration) {
	minD, maxD = w.ReconnectMin, w.ReconnectMax
	if minD <= 0 {
		minD = DefaultReconnectMin
	}
	if maxD <= 0 {
		maxD = DefaultReconnectMax
	}
	if maxD < minD {
		maxD = minD
	}
	return minD, maxD
}

func (w *Watcher) connect(ctx context.Context) (MonitorConn, error) {
	if w.Connect != nil {
		return w.Connect(ctx)
	}
	return Connect(ctx)
}

func (w *Watcher) isEnabled() bool {
	return w.Enabled != nil && w.Enabled()
}

// Status returns the current watcher status ("off" before the first check).
func (w *Watcher) Status() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.status == "" {
		return StatusOff
	}
	return w.status
}

// Err returns the last error message ("" unless Status is error or dbus_unavailable).
func (w *Watcher) Err() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.err
}

// SeenApps returns apps seen since Alma started: busiest first, then most recent.
func (w *Watcher) SeenApps(limit int) []macnotify.SeenApp {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.loadSeenLocked()
	out := make([]macnotify.SeenApp, 0, len(w.order))
	for _, id := range w.order {
		e := *w.seen[id]
		e.Chats = append([]macnotify.SeenChat(nil), e.Chats...)
		out = append(out, e)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].LastAt > out[j].LastAt
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// Info returns the {status, platform, error?, apps} payload for PersonalOverview.
func (w *Watcher) Info() *jsonx.Object {
	o := jsonx.NewObject()
	o.Set("status", w.Status())
	o.Set("platform", "linux")
	if msg := w.Err(); msg != "" {
		o.Set("error", msg)
	}
	apps := []any{}
	for _, a := range w.SeenApps(30) {
		apps = append(apps, macnotify.SeenAppJSON(a))
	}
	o.Set("apps", apps)
	return o
}

// Poke wakes the Run loop immediately (non-blocking), e.g. after settings change.
func (w *Watcher) Poke() {
	w.mu.Lock()
	ch := w.pokeCh
	w.mu.Unlock()
	if ch == nil {
		return
	}
	select {
	case ch <- struct{}{}:
	default:
	}
}

// Poll checks/refreshes the watcher status immediately (POST /api/personal/notifications/check).
func (w *Watcher) Poll() {
	if w.goos() != "linux" {
		w.setStatus(StatusUnsupported, "")
		return
	}
	enabled := w.isEnabled()

	w.mu.Lock()
	started := w.started
	cur := w.status
	if cur == "" {
		cur = StatusOff
	}
	runCtx := w.runCtx
	if !started {
		w.mu.Unlock()
		// One-shot probe when Run() was never started (e.g. unit tests).
		if !enabled {
			w.setStatus(StatusOff, "")
			return
		}
		pctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		mc, err := w.connect(pctx)
		if err != nil {
			w.applyConnectErr(err)
			return
		}
		_ = mc.Close()
		w.setStatus(StatusOK, "")
		return
	}
	if (enabled && cur == StatusOK) || (!enabled && cur == StatusOff) {
		w.mu.Unlock()
		return
	}
	waitCh := make(chan struct{})
	w.checkWaiters = append(w.checkWaiters, waitCh)
	w.mu.Unlock()

	w.Poke()
	t := time.NewTimer(4 * time.Second)
	defer t.Stop()
	select {
	case <-waitCh:
	case <-runCtx.Done():
	case <-t.C:
	}
}

// Run monitors notifications until ctx is cancelled.
func (w *Watcher) Run(ctx context.Context) {
	w.mu.Lock()
	if w.started {
		w.mu.Unlock()
		return
	}
	w.started = true
	w.runCtx = ctx
	w.pokeCh = make(chan struct{}, 1)
	w.mu.Unlock()
	defer func() { closeWaiters(w.takeCheckWaiters()) }()

	if w.goos() != "linux" {
		w.setStatus(StatusUnsupported, "")
		closeWaiters(w.takeCheckWaiters())
		<-ctx.Done()
		return
	}

	minBackoff, maxBackoff := w.reconnectBounds()
	backoff := minBackoff

	for {
		if ctx.Err() != nil {
			w.clearPending()
			return
		}
		waiters := w.takeCheckWaiters()
		if !w.isEnabled() {
			w.clearPending()
			w.setStatus(StatusOff, "")
			closeWaiters(waiters)
			backoff = minBackoff
			if !w.waitOrPoke(ctx, w.pollInterval()) {
				return
			}
			continue
		}

		mc, err := w.connect(ctx)
		if err != nil {
			if ctx.Err() != nil {
				closeWaiters(waiters)
				return
			}
			w.applyConnectErr(err)
			closeWaiters(waiters)
			if !w.waitOrPoke(ctx, backoff) {
				return
			}
			backoff *= 2
			if backoff > maxBackoff {
				backoff = maxBackoff
			}
			continue
		}

		backoff = minBackoff
		w.setStatus(StatusOK, "")
		closeWaiters(waiters)

		disconnected := w.runConnected(ctx, mc)
		_ = mc.Close()
		if ctx.Err() != nil {
			return
		}
		if !disconnected {
			// Disabled while connected.
			w.setStatus(StatusOff, "")
			closeWaiters(w.takeCheckWaiters())
			continue
		}
		// Stream dropped unexpectedly while enabled (e.g. session bus restart).
		if derr := mc.Err(); derr != nil && IsBusUnavailable(derr) {
			w.setStatus(StatusDBusUnavailable, derr.Error())
		} else if derr != nil {
			w.setStatus(StatusError, derr.Error())
		}
		// Wait briefly before reconnecting (cancellable by Poke or ctx).
		if !w.waitOrPoke(ctx, backoff) {
			return
		}
		backoff *= 2
		if backoff > maxBackoff {
			backoff = maxBackoff
		}
	}
}

func (w *Watcher) applyConnectErr(err error) {
	if IsBusUnavailable(err) {
		w.setStatus(StatusDBusUnavailable, err.Error())
		return
	}
	w.setStatus(StatusError, err.Error())
}

// runConnected reads notifications from mc until disabled, ctx cancelled, or
// mc disconnects. Returns true when mc disconnected while still enabled.
func (w *Watcher) runConnected(ctx context.Context, mc MonitorConn) bool {
	msgCh := mc.Messages()
	tick := time.NewTicker(w.pollInterval())
	defer tick.Stop()

	var batchTimer *time.Timer
	var batchCh <-chan time.Time
	stopBatch := func() {
		if batchTimer != nil {
			if !batchTimer.Stop() {
				select {
				case <-batchTimer.C:
				default:
				}
			}
			batchTimer = nil
			batchCh = nil
		}
	}
	defer stopBatch()

	for {
		select {
		case <-ctx.Done():
			w.clearPending()
			w.flushSeen()
			return false
		case <-w.pokeCh:
			waiters := w.takeCheckWaiters()
			if !w.isEnabled() {
				w.clearPending()
				w.setStatus(StatusOff, "")
				closeWaiters(waiters)
				return false
			}
			closeWaiters(waiters)
		case <-tick.C:
			w.flushSeen()
			if !w.isEnabled() {
				w.clearPending()
				return false
			}
		case <-batchCh:
			batchTimer = nil
			batchCh = nil
			w.flushPending()
		case raw, ok := <-msgCh:
			if !ok {
				stopBatch()
				w.flushPending()
				w.flushSeen()
				return w.isEnabled()
			}
			if w.ingest(raw) && batchTimer == nil {
				batchTimer = time.NewTimer(w.batchWindow())
				batchCh = batchTimer.C
			}
		}
	}
}

// ingest processes one decoded D-Bus notification. Returns true when pending
// notifications exist and need a flush timer.
func (w *Watcher) ingest(raw RawNotification) bool {
	if IsSystemNotification(raw) {
		return len(w.pending) > 0
	}
	w.seq++
	n, ok := Normalize(raw, w.seq)
	if !ok {
		return len(w.pending) > 0
	}
	now := w.now()
	if w.isDuplicate(n, now) {
		return len(w.pending) > 0
	}

	stamp := now.UTC().Format("2006-01-02T15:04:05.000Z")
	w.mu.Lock()
	e := w.seenLocked(n.BundleID, n.App)
	e.Count++
	e.LastAt = stamp
	e.AddChat(macnotify.ChatName(n))
	w.mu.Unlock()
	w.seenDirty = true
	if now.Sub(w.savedAt) >= seenSaveEvery {
		w.flushSeen()
	}
	if w.OnSeen != nil {
		w.OnSeen()
	}

	var muted []string
	if w.Muted != nil {
		muted = w.Muted()
	}
	if IsSkippedApp(n.BundleID, muted) {
		return len(w.pending) > 0
	}

	item := pendingItem{
		notif:      n,
		replacesID: raw.ReplacesID,
		notifID:    raw.NotifID,
		sender:     raw.Sender,
	}
	if !w.coalescePending(item) {
		w.pending = append(w.pending, item)
	}
	return len(w.pending) > 0
}

func (w *Watcher) coalescePending(item pendingItem) bool {
	if item.replacesID > 0 {
		for i := len(w.pending) - 1; i >= 0; i-- {
			p := &w.pending[i]
			if p.replacesID == item.replacesID && (p.notif.BundleID == item.notif.BundleID || (item.sender != "" && p.sender == item.sender)) {
				p.notif = item.notif
				return true
			}
		}
	}
	if item.notifID != "" {
		for i := len(w.pending) - 1; i >= 0; i-- {
			p := &w.pending[i]
			if p.notifID == item.notifID && p.notif.BundleID == item.notif.BundleID {
				p.notif = item.notif
				return true
			}
		}
	}
	return false
}

func (w *Watcher) isDuplicate(n macnotify.Notification, now time.Time) bool {
	win := w.dedupeWindow()
	if win <= 0 {
		return false
	}
	if w.dedupe == nil {
		w.dedupe = make(map[dedupeKey]time.Time)
	}
	k := dedupeKey{
		bundleID: n.BundleID,
		title:    strings.ToLower(n.Title),
		body:     strings.ToLower(n.Body),
	}
	if prev, ok := w.dedupe[k]; ok && now.Sub(prev) < win {
		return true
	}
	w.dedupe[k] = now
	if len(w.dedupe) > 256 {
		cutoff := now.Add(-win)
		for dk, ts := range w.dedupe {
			if ts.Before(cutoff) {
				delete(w.dedupe, dk)
			}
		}
	}
	return false
}

func (w *Watcher) clearPending() {
	w.pending = nil
}

func (w *Watcher) flushPending() {
	if len(w.pending) == 0 {
		return
	}
	items := w.pending
	w.pending = nil
	if !w.isEnabled() {
		return
	}
	var muted []string
	if w.Muted != nil {
		muted = w.Muted()
	}
	keep := make([]macnotify.Notification, 0, len(items))
	for _, it := range items {
		if !IsSkippedApp(it.notif.BundleID, muted) {
			keep = append(keep, it.notif)
		}
	}
	if len(keep) == 0 || w.OnBatch == nil {
		return
	}
	for _, b := range macnotify.BatchByApp(keep, DefaultPerApp) {
		w.OnBatch(b)
	}
}

func (w *Watcher) seenLocked(id, app string) *macnotify.SeenApp {
	w.loadSeenLocked()
	e := w.seen[id]
	if e == nil {
		e = &macnotify.SeenApp{BundleID: id, App: app}
		w.seen[id] = e
		w.order = append(w.order, id)
	}
	return e
}

func (w *Watcher) setStatus(s, msg string) {
	w.mu.Lock()
	if s == StatusError || s == StatusDBusUnavailable {
		w.err = msg
	} else {
		w.err = ""
	}
	cur := w.status
	if cur == "" {
		cur = StatusOff
	}
	if s == cur {
		w.mu.Unlock()
		return
	}
	w.status = s
	w.mu.Unlock()
	if w.OnStatus != nil {
		w.OnStatus(s)
	}
}

func (w *Watcher) takeCheckWaiters() []chan struct{} {
	w.mu.Lock()
	ws := w.checkWaiters
	w.checkWaiters = nil
	w.mu.Unlock()
	return ws
}

func closeWaiters(ws []chan struct{}) {
	for _, ch := range ws {
		close(ch)
	}
}

func (w *Watcher) waitOrPoke(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-w.pokeCh:
		return true
	case <-t.C:
		return true
	}
}

// seenSaveEvery is how often a burst of notifications rewrites SeenFile.
const seenSaveEvery = 3 * time.Second

// loadSeenLocked reads SeenFile into seen once (w.mu held).
func (w *Watcher) loadSeenLocked() {
	if w.seen == nil {
		w.seen = map[string]*macnotify.SeenApp{}
	}
	if w.seenLoaded {
		return
	}
	w.seenLoaded = true
	for _, a := range macnotify.LoadSeen(w.SeenFile) {
		if w.seen[a.BundleID] == nil {
			e := a
			w.seen[a.BundleID] = &e
			w.order = append(w.order, a.BundleID)
		}
	}
}

// flushSeen writes seen to SeenFile when it changed (Run goroutine).
func (w *Watcher) flushSeen() {
	if !w.seenDirty || w.SeenFile == "" {
		return
	}
	w.seenDirty = false
	w.savedAt = w.now()
	_ = macnotify.SaveSeen(w.SeenFile, w.SeenApps(0))
}
