package herdr

import (
	"log"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// ScheduledResume is a deferred "Continue" send armed for a Herdr pane after
// hitting a usage limit (Discord: Taichi94).
type ScheduledResume struct {
	PaneID string
	SendAt int64 // Unix ms
	Text   string
}

// JSON encodes ScheduledResume for snapshots and API responses.
func (s *ScheduledResume) JSON() *jsonx.Object {
	if s == nil {
		return nil
	}
	o := jsonx.NewRecord(2)
	o.Set("send_at", float64(s.SendAt))
	o.Set("text", s.Text)
	return o
}

// ResumeScheduler manages per-pane scheduled auto-resume sends on the server.
type ResumeScheduler struct {
	Send       func(paneID, text string) error
	Redecorate func()
	Now        func() time.Time

	mu    sync.Mutex
	items map[string]*scheduledResumeEntry
}

type scheduledResumeEntry struct {
	info  ScheduledResume
	timer *time.Timer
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
	if text == "" {
		text = "Continue"
	}
	nowMs := rs.now().UnixMilli()
	if sendAtMs < nowMs+1_000 {
		sendAtMs = nowMs + 1_000
	}
	info := ScheduledResume{PaneID: paneID, SendAt: sendAtMs, Text: text}
	delay := time.Duration(sendAtMs-nowMs) * time.Millisecond

	rs.mu.Lock()
	if rs.items == nil {
		rs.items = map[string]*scheduledResumeEntry{}
	}
	if prev, ok := rs.items[paneID]; ok && prev.timer != nil {
		prev.timer.Stop()
	}
	entry := &scheduledResumeEntry{info: info}
	entry.timer = time.AfterFunc(delay, func() {
		rs.fire(paneID, entry)
	})
	rs.items[paneID] = entry
	rs.mu.Unlock()

	rs.redecorate()
	return info
}

func (rs *ResumeScheduler) fire(paneID string, entry *scheduledResumeEntry) {
	rs.mu.Lock()
	cur, ok := rs.items[paneID]
	if !ok || cur != entry {
		rs.mu.Unlock()
		return
	}
	delete(rs.items, paneID)
	text := entry.info.Text
	rs.mu.Unlock()

	rs.redecorate()
	if rs.Send != nil {
		if err := rs.Send(paneID, text); err != nil {
			log.Printf("[herdr] scheduled resume %s failed: %v", paneID, err)
		}
	}
}

// Cancel removes any pending scheduled resume for paneID. Returns true if one existed.
func (rs *ResumeScheduler) Cancel(paneID string) bool {
	if rs == nil || paneID == "" {
		return false
	}
	rs.mu.Lock()
	prev, ok := rs.items[paneID]
	if ok {
		if prev.timer != nil {
			prev.timer.Stop()
		}
		delete(rs.items, paneID)
	}
	rs.mu.Unlock()
	if ok {
		rs.redecorate()
	}
	return ok
}

// StopAll stops all pending resume timers (for clean shutdown).
func (rs *ResumeScheduler) StopAll() {
	if rs == nil {
		return
	}
	rs.mu.Lock()
	for id, e := range rs.items {
		if e.timer != nil {
			e.timer.Stop()
		}
		delete(rs.items, id)
	}
	rs.mu.Unlock()
}
