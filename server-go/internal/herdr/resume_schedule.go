package herdr

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

const (
	// ResumeLimitMargin is the safety buffer added past a parsed reset time
	// before auto-resuming a rate-limited Herdr pane (matching Alma main chat).
	ResumeLimitMargin = 30 * time.Second

	// ResumeReasonUsageLimit marks a snooze armed for a provider usage/rate limit.
	ResumeReasonUsageLimit = "usage_limit"
	// ResumeReasonManual marks a user-initiated manual snooze (no prompt sent unless set).
	ResumeReasonManual = "manual"

	resumeMaxWaitMs      = int64(8 * 24 * time.Hour / time.Millisecond)
	resumeMaxAutoRuns    = 3
	resumeStaleGraceMs   = int64(12 * time.Hour / time.Millisecond)
	resumeReloadDelayMs  = int64(5 * time.Second / time.Millisecond)
)

var resumeNoResetBackoffMs = []int64{
	int64(5 * time.Minute / time.Millisecond),
	int64(15 * time.Minute / time.Millisecond),
	int64(45 * time.Minute / time.Millisecond),
}

// ScheduledResume is a deferred "Continue" send or snooze armed for a Herdr
// pane (Discord: Taichi94, chumyin).
type ScheduledResume struct {
	PaneID      string `json:"pane_id"`
	SendAt      int64  `json:"send_at"`                // Unix ms
	Text        string `json:"text"`                   // "" for manual snooze without prompt
	Auto        bool   `json:"auto,omitempty"`         // true when auto-armed on usage_limit
	Reason      string `json:"reason,omitempty"`       // "usage_limit" | "manual"
	IncidentKey string `json:"incident_key,omitempty"` // internal deduplication key
	SnoozedAt   int64  `json:"snoozed_at,omitempty"`   // Unix ms when snoozed
}

// ScheduleResumeOptions configures ScheduleWithOptions.
type ScheduleResumeOptions struct {
	Auto        bool
	Reason      string
	IncidentKey string
}

// JSON encodes ScheduledResume for snapshots and API responses.
func (s *ScheduledResume) JSON() *jsonx.Object {
	if s == nil {
		return nil
	}
	o := jsonx.NewRecord(5)
	o.Set("send_at", float64(s.SendAt))
	o.Set("text", s.Text)
	if s.Auto {
		o.Set("auto", true)
	}
	reason := s.Reason
	if reason == "" {
		reason = ResumeReasonUsageLimit
	}
	o.Set("reason", reason)
	if s.SnoozedAt > 0 {
		o.Set("snoozed_at", float64(s.SnoozedAt))
	}
	return o
}

// ResumeScheduler manages per-pane scheduled auto-resume sends and snoozes on
// the server (Discord: Taichi94, chumyin).
type ResumeScheduler struct {
	Send        func(paneID, text string) error
	IsWorking   func(paneID string) bool
	ClearHealth func(paneID string)
	AutoEnabled func() bool
	Redecorate  func()
	Now         func() time.Time
	File        string // optional JSON persistence file

	mu        sync.Mutex
	saveMu    sync.Mutex
	saveWg    sync.WaitGroup
	items     map[string]*scheduledResumeEntry
	dismissed map[string]string // paneID -> incident key cancelled/resumed by user
	fired     map[string]string // paneID -> incident key already fired
	autoRuns  map[string]int    // paneID -> consecutive auto-resumes without working
}

type scheduledResumeEntry struct {
	info  ScheduledResume
	timer *time.Timer
}

type persistedResumes struct {
	Items []ScheduledResume `json:"items"`
}

func (rs *ResumeScheduler) now() time.Time {
	if rs.Now != nil {
		return rs.Now()
	}
	return time.Now()
}

func (rs *ResumeScheduler) redecorate() {
	if rs.Redecorate != nil {
		rs.Redecorate()
	}
}

func (rs *ResumeScheduler) autoEnabled() bool {
	if rs.AutoEnabled == nil {
		return true
	}
	return rs.AutoEnabled()
}

func (rs *ResumeScheduler) initLocked() {
	if rs.items == nil {
		rs.items = map[string]*scheduledResumeEntry{}
	}
	if rs.dismissed == nil {
		rs.dismissed = map[string]string{}
	}
	if rs.fired == nil {
		rs.fired = map[string]string{}
	}
	if rs.autoRuns == nil {
		rs.autoRuns = map[string]int{}
	}
}

func (rs *ResumeScheduler) snapshotForDiskLocked() []ScheduledResume {
	out := make([]ScheduledResume, 0, len(rs.items))
	for _, e := range rs.items {
		out = append(out, e.info)
	}
	return out
}

func (rs *ResumeScheduler) saveAsync() {
	if rs == nil || rs.File == "" {
		return
	}
	file := rs.File
	rs.saveWg.Add(1)
	go func() {
		defer rs.saveWg.Done()
		rs.saveMu.Lock()
		defer rs.saveMu.Unlock()
		rs.mu.Lock()
		items := rs.snapshotForDiskLocked()
		rs.mu.Unlock()
		data, err := json.Marshal(persistedResumes{Items: items})
		if err != nil {
			return
		}
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			return
		}
		tmp := file + ".tmp"
		if err := os.WriteFile(tmp, data, 0o600); err != nil {
			return
		}
		_ = os.Rename(tmp, file)
	}()
}

// Load restores pending scheduled resumes from rs.File (if configured).
func (rs *ResumeScheduler) Load() {
	if rs == nil || rs.File == "" {
		return
	}
	raw, err := os.ReadFile(rs.File)
	if err != nil {
		return
	}
	var doc persistedResumes
	if json.Unmarshal(raw, &doc) != nil {
		return
	}
	nowMs := rs.now().UnixMilli()
	rs.mu.Lock()
	rs.initLocked()
	changed := false
	for _, it := range doc.Items {
		if it.PaneID == "" || it.SendAt <= 0 {
			continue
		}
		if it.SendAt <= nowMs-resumeStaleGraceMs {
			changed = true
			continue
		}
		sendAt := it.SendAt
		delayMs := sendAt - nowMs
		if delayMs < resumeReloadDelayMs {
			delayMs = resumeReloadDelayMs
		}
		entry := &scheduledResumeEntry{info: it}
		paneID := it.PaneID
		entry.timer = time.AfterFunc(time.Duration(delayMs)*time.Millisecond, func() {
			rs.fire(paneID, entry)
		})
		rs.items[paneID] = entry
	}
	rs.mu.Unlock()
	if changed {
		rs.saveAsync()
	}
}

// Get returns the active scheduled resume for paneID, or nil.
func (rs *ResumeScheduler) Get(paneID string) *ScheduledResume {
	if rs == nil || paneID == "" {
		return nil
	}
	rs.mu.Lock()
	defer rs.mu.Unlock()
	e, ok := rs.items[paneID]
	if !ok {
		return nil
	}
	cp := e.info
	return &cp
}

// Schedule arms (or replaces) a scheduled resume send for paneID at sendAtMs.
func (rs *ResumeScheduler) Schedule(paneID string, sendAtMs int64, text string) ScheduledResume {
	return rs.ScheduleWithOptions(paneID, sendAtMs, text, ScheduleResumeOptions{
		Reason: ResumeReasonUsageLimit,
	})
}

// ScheduleWithOptions arms (or replaces) a scheduled resume or manual snooze.
func (rs *ResumeScheduler) ScheduleWithOptions(paneID string, sendAtMs int64, text string, opts ScheduleResumeOptions) ScheduledResume {
	reason := opts.Reason
	if reason == "" {
		reason = ResumeReasonUsageLimit
	}
	if reason != ResumeReasonManual && text == "" {
		text = "Continue"
	}
	nowMs := rs.now().UnixMilli()
	if sendAtMs < nowMs+1_000 {
		sendAtMs = nowMs + 1_000
	}
	info := ScheduledResume{
		PaneID:      paneID,
		SendAt:      sendAtMs,
		Text:        text,
		Auto:        opts.Auto,
		Reason:      reason,
		IncidentKey: opts.IncidentKey,
		SnoozedAt:   nowMs,
	}
	delay := time.Duration(sendAtMs-nowMs) * time.Millisecond

	rs.mu.Lock()
	rs.initLocked()
	if prev, ok := rs.items[paneID]; ok && prev.timer != nil {
		prev.timer.Stop()
	}
	if !opts.Auto {
		delete(rs.dismissed, paneID)
	}
	entry := &scheduledResumeEntry{info: info}
	entry.timer = time.AfterFunc(delay, func() {
		rs.fire(paneID, entry)
	})
	rs.items[paneID] = entry
	rs.mu.Unlock()

	rs.saveAsync()
	rs.redecorate()
	return info
}

// ObserveUsageLimit automatically snoozes and arms an auto-resume for paneID
// when a usage-limit incident is detected and auto-resume is enabled.
// It is safe to call from PaneExtras (it never invokes Redecorate synchronously).
func (rs *ResumeScheduler) ObserveUsageLimit(paneID string, info *UsageLimitInfo) *ScheduledResume {
	if rs == nil || paneID == "" || info == nil {
		return nil
	}
	if !rs.autoEnabled() || IsBillingQuotaWithoutReset(info) {
		return rs.Get(paneID)
	}
	incKey := info.IncidentKey()
	nowMs := rs.now().UnixMilli()

	rs.mu.Lock()
	rs.initLocked()
	if cur, ok := rs.items[paneID]; ok {
		cp := cur.info
		rs.mu.Unlock()
		return &cp
	}
	if incKey != "" && (rs.dismissed[paneID] == incKey || rs.fired[paneID] == incKey) {
		rs.mu.Unlock()
		return nil
	}

	var sendAtMs int64
	marginMs := int64(ResumeLimitMargin / time.Millisecond)
	switch {
	case info.ResetAt > nowMs && info.ResetAt-nowMs <= resumeMaxWaitMs:
		sendAtMs = info.ResetAt + marginMs
	case info.ResetAt > 0 && info.ResetAt <= nowMs:
		sendAtMs = nowMs + marginMs
	default:
		n := rs.autoRuns[paneID]
		if n >= resumeMaxAutoRuns {
			rs.mu.Unlock()
			return nil
		}
		idx := n
		if idx >= len(resumeNoResetBackoffMs) {
			idx = len(resumeNoResetBackoffMs) - 1
		}
		sendAtMs = nowMs + resumeNoResetBackoffMs[idx]
	}

	sched := ScheduledResume{
		PaneID:      paneID,
		SendAt:      sendAtMs,
		Text:        "Continue",
		Auto:        true,
		Reason:      ResumeReasonUsageLimit,
		IncidentKey: incKey,
		SnoozedAt:   nowMs,
	}
	delay := time.Duration(sendAtMs-nowMs) * time.Millisecond
	if delay < time.Second {
		delay = time.Second
	}
	entry := &scheduledResumeEntry{info: sched}
	entry.timer = time.AfterFunc(delay, func() {
		rs.fire(paneID, entry)
	})
	rs.items[paneID] = entry
	rs.mu.Unlock()

	log.Printf("[herdr] auto-snoozed %s until %s (incident=%s)", paneID, time.UnixMilli(sendAtMs).UTC().Format(time.RFC3339), incKey)
	rs.saveAsync()
	return &sched
}

func (rs *ResumeScheduler) fire(paneID string, entry *scheduledResumeEntry) {
	rs.mu.Lock()
	rs.initLocked()
	cur, ok := rs.items[paneID]
	if !ok || cur != entry {
		rs.mu.Unlock()
		return
	}
	delete(rs.items, paneID)
	info := entry.info
	if info.IncidentKey != "" {
		rs.fired[paneID] = info.IncidentKey
	}
	if info.Auto {
		rs.autoRuns[paneID]++
	}
	rs.mu.Unlock()

	rs.saveAsync()
	if rs.ClearHealth != nil {
		rs.ClearHealth(paneID)
	}
	rs.redecorate()

	if info.Reason == ResumeReasonManual && info.Text == "" {
		return
	}
	if rs.IsWorking != nil && rs.IsWorking(paneID) {
		return
	}
	if rs.Send != nil && info.Text != "" {
		if err := rs.Send(paneID, info.Text); err != nil {
			log.Printf("[herdr] scheduled resume %s failed: %v", paneID, err)
		}
	}
}

// Cancel removes any pending scheduled resume for paneID. Returns true if one
// existed. If the cancelled item was armed for a usage-limit incident, that
// incident is remembered so it will not immediately re-arm.
func (rs *ResumeScheduler) Cancel(paneID string) bool {
	if rs == nil || paneID == "" {
		return false
	}
	rs.mu.Lock()
	rs.initLocked()
	prev, ok := rs.items[paneID]
	if ok {
		if prev.timer != nil {
			prev.timer.Stop()
		}
		if prev.info.IncidentKey != "" {
			rs.dismissed[paneID] = prev.info.IncidentKey
		}
		delete(rs.items, paneID)
	}
	rs.mu.Unlock()
	if ok {
		rs.saveAsync()
		rs.redecorate()
	}
	return ok
}

// CancelBecauseWorking cancels any pending resume when the pane starts working
// and resets incident dismissal/run counters so future limits auto-snooze again.
func (rs *ResumeScheduler) CancelBecauseWorking(paneID string) bool {
	if rs == nil || paneID == "" {
		return false
	}
	rs.mu.Lock()
	rs.initLocked()
	prev, ok := rs.items[paneID]
	if ok {
		if prev.timer != nil {
			prev.timer.Stop()
		}
		delete(rs.items, paneID)
	}
	delete(rs.dismissed, paneID)
	delete(rs.fired, paneID)
	delete(rs.autoRuns, paneID)
	rs.mu.Unlock()
	if ok {
		rs.saveAsync()
		rs.redecorate()
	}
	return ok
}

// ResumeNow cancels any pending snooze for paneID and (when sendPrompt is true)
// immediately sends the resume prompt to wake the pane.
func (rs *ResumeScheduler) ResumeNow(paneID, text string, sendPrompt bool) (bool, error) {
	if rs == nil || paneID == "" {
		return false, nil
	}
	rs.mu.Lock()
	rs.initLocked()
	prev, had := rs.items[paneID]
	var prevInfo ScheduledResume
	if had {
		if prev.timer != nil {
			prev.timer.Stop()
		}
		prevInfo = prev.info
		if prevInfo.IncidentKey != "" {
			rs.dismissed[paneID] = prevInfo.IncidentKey
		}
		delete(rs.items, paneID)
	}
	rs.mu.Unlock()

	if had {
		rs.saveAsync()
	}
	if rs.ClearHealth != nil {
		rs.ClearHealth(paneID)
	}
	rs.redecorate()

	if !sendPrompt {
		return had, nil
	}
	prompt := text
	if prompt == "" {
		prompt = prevInfo.Text
	}
	if prompt == "" {
		prompt = "Continue"
	}
	if rs.Send != nil {
		if err := rs.Send(paneID, prompt); err != nil {
			return had, err
		}
	}
	return had, nil
}

// StopAll stops all pending resume timers and waits for in-flight saves.
func (rs *ResumeScheduler) StopAll() {
	if rs == nil {
		return
	}
	rs.mu.Lock()
	for _, e := range rs.items {
		if e.timer != nil {
			e.timer.Stop()
		}
	}
	rs.mu.Unlock()
	rs.saveWg.Wait()
	rs.mu.Lock()
	for id := range rs.items {
		delete(rs.items, id)
	}
	rs.mu.Unlock()
}
