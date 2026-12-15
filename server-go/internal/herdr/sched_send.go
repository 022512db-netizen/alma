package herdr

// Scheduled send for a herdr chat: a message the user wrote that the
// server types into the agent's chat by itself at a chosen time, the herdr
// counterpart of a thread's scheduled send (electron/scheduledSend.ts).
// Mirrored by electron/herdr/sched-send.ts: change both together.
//
// It is not a ScheduledResume. A resume is the server's own "Continue" for
// a usage limit: it is dropped when the agent is already working again and
// cancelled the moment it starts. A scheduled send is the user's words, so
// it is never dropped for that: a due send waits while the agent works or
// waits on the user (a permission question would take the text as its
// answer) and goes out once the agent is idle. One per chat; setting
// another replaces it. It is cleared when it is sent or cancelled, kept on
// disk so it survives a restart, and one that came due while Alma was off
// goes out when it starts. Panes carry it as scheduled_send.

import (
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

const (
	// SchedSendMaxText is MAX_TEXT_LENGTH in electron/scheduledSend.ts.
	SchedSendMaxText = 4000
	// SchedSendMaxAhead: further ahead than this is a typo, not a plan.
	SchedSendMaxAhead = 30 * 24 * time.Hour

	schedSendHold      = 3 * time.Second  // a due send the agent is busy for looks again
	schedSendRetry     = 30 * time.Second // after a failed send
	schedSendMaxTries  = 20               // failed sends before it is given up
	schedSendBootDelay = 5 * time.Second  // a send due at boot waits for herdr to come up
)

// ScheduledSend is one chat's scheduled message.
type ScheduledSend struct {
	PaneID    string `json:"pane_id"`
	Text      string `json:"text"`
	At        int64  `json:"at"`         // ms epoch when it goes out
	CreatedAt int64  `json:"created_at"` // ms epoch when it was set
}

// JSON is the send as panes and the routes carry it.
func (s *ScheduledSend) JSON() *jsonx.Object {
	if s == nil {
		return nil
	}
	o := jsonx.NewRecord(3)
	o.Set("text", s.Text)
	o.Set("at", float64(s.At))
	o.Set("created_at", float64(s.CreatedAt))
	return o
}

// ParseSchedSendAt reads a request's at: ms epoch (number or numeric
// string) or an ISO 8601 time, as parseAt in electron/scheduledSend.ts.
func ParseSchedSendAt(v any) (int64, bool) {
	switch t := v.(type) {
	case float64:
		if t > 0 {
			return int64(t + 0.5), true
		}
	case string:
		s := strings.TrimSpace(t)
		if s == "" {
			return 0, false
		}
		if n, err := strconv.ParseFloat(s, 64); err == nil {
			if n > 0 {
				return int64(n + 0.5), true
			}
			return 0, false
		}
		for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.000Z07:00", "2006-01-02T15:04", "2006-01-02"} {
			if tm, err := time.Parse(layout, s); err == nil {
				return tm.UnixMilli(), true
			}
		}
	}
	return 0, false
}

// SendScheduler holds the chats' scheduled sends and fires them.
type SendScheduler struct {
	// Send types text into the chat and submits it.
	Send func(paneID, text string) error
	// Hold: the chat cannot take a message now (its agent works or waits on
	// the user, or herdr is offline). Called without the lock held.
	Hold       func(paneID string) bool
	Redecorate func()
	Now        func() time.Time
	// After is time.AfterFunc (tests replace it).
	After func(d time.Duration, f func()) (stop func())
	File  string // persistence; "" keeps them in memory

	mu     sync.Mutex
	saveMu sync.Mutex
	items  map[string]*schedSendEntry
}

type schedSendEntry struct {
	info  ScheduledSend
	stop  func()
	tries int
}

var errSchedSendText = errors.New("text is required")

func (ss *SendScheduler) now() time.Time {
	if ss.Now != nil {
		return ss.Now()
	}
	return time.Now()
}

func (ss *SendScheduler) after(d time.Duration, f func()) func() {
	if ss.After != nil {
		return ss.After(d, f)
	}
	t := time.AfterFunc(d, f)
	return func() { t.Stop() }
}

func (ss *SendScheduler) redecorate() {
	if ss.Redecorate != nil {
		ss.Redecorate()
	}
}

// armLocked sets e's timer to fire after d.
func (ss *SendScheduler) armLocked(paneID string, e *schedSendEntry, d time.Duration) {
	if e.stop != nil {
		e.stop()
	}
	if d < 0 {
		d = 0
	}
	e.stop = ss.after(d, func() { ss.fire(paneID, e) })
}

// Get is the chat's scheduled send, nil for none.
func (ss *SendScheduler) Get(paneID string) *ScheduledSend {
	if ss == nil || paneID == "" {
		return nil
	}
	ss.mu.Lock()
	defer ss.mu.Unlock()
	e := ss.items[paneID]
	if e == nil {
		return nil
	}
	cp := e.info
	return &cp
}

// Set schedules text for paneID at atMs, replacing the chat's previous one.
// A time already past is now: "send now" is the same call.
func (ss *SendScheduler) Set(paneID, text string, atMs int64) (ScheduledSend, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return ScheduledSend{}, errSchedSendText
	}
	if len([]rune(text)) > SchedSendMaxText {
		return ScheduledSend{}, errors.New("text is longer than " + strconv.Itoa(SchedSendMaxText) + " characters")
	}
	nowMs := ss.now().UnixMilli()
	if atMs-nowMs > SchedSendMaxAhead.Milliseconds() {
		return ScheduledSend{}, errors.New("at is more than 30 days ahead")
	}
	if atMs < nowMs {
		atMs = nowMs
	}
	info := ScheduledSend{PaneID: paneID, Text: text, At: atMs, CreatedAt: nowMs}
	ss.mu.Lock()
	if ss.items == nil {
		ss.items = map[string]*schedSendEntry{}
	}
	if prev := ss.items[paneID]; prev != nil && prev.stop != nil {
		prev.stop()
	}
	e := &schedSendEntry{info: info}
	ss.items[paneID] = e
	ss.armLocked(paneID, e, time.Duration(atMs-nowMs)*time.Millisecond)
	ss.mu.Unlock()
	ss.save()
	ss.redecorate()
	return info, nil
}

// Cancel drops the chat's scheduled send; false when it had none.
func (ss *SendScheduler) Cancel(paneID string) bool {
	if ss == nil || paneID == "" {
		return false
	}
	ss.mu.Lock()
	e := ss.items[paneID]
	if e != nil {
		if e.stop != nil {
			e.stop()
		}
		delete(ss.items, paneID)
	}
	ss.mu.Unlock()
	if e == nil {
		return false
	}
	ss.save()
	ss.redecorate()
	return true
}

// current: e is still the chat's send (not replaced or cancelled).
func (ss *SendScheduler) currentLocked(paneID string, e *schedSendEntry) bool {
	return ss.items != nil && ss.items[paneID] == e
}

func (ss *SendScheduler) fire(paneID string, e *schedSendEntry) {
	ss.mu.Lock()
	if !ss.currentLocked(paneID, e) {
		ss.mu.Unlock()
		return
	}
	ss.mu.Unlock()
	hold := ss.Hold != nil && ss.Hold(paneID)
	ss.mu.Lock()
	if !ss.currentLocked(paneID, e) {
		ss.mu.Unlock()
		return
	}
	if hold {
		ss.armLocked(paneID, e, schedSendHold)
		ss.mu.Unlock()
		return
	}
	delete(ss.items, paneID)
	ss.mu.Unlock()
	ss.save()
	ss.redecorate()

	var err error
	if ss.Send != nil {
		err = ss.Send(paneID, e.info.Text)
	}
	if err == nil {
		return
	}
	e.tries++
	if e.tries >= schedSendMaxTries {
		log.Printf("[herdr] scheduled send %s given up after %d tries: %v", paneID, e.tries, err)
		return
	}
	log.Printf("[herdr] scheduled send %s failed (try %d): %v", paneID, e.tries, err)
	ss.mu.Lock()
	if ss.items == nil {
		ss.items = map[string]*schedSendEntry{}
	}
	if ss.items[paneID] != nil { // the user set another meanwhile
		ss.mu.Unlock()
		return
	}
	ss.items[paneID] = e
	ss.armLocked(paneID, e, schedSendRetry)
	ss.mu.Unlock()
	ss.save()
	ss.redecorate()
}

type persistedSchedSends struct {
	Items []ScheduledSend `json:"items"`
}

func (ss *SendScheduler) save() {
	if ss == nil || ss.File == "" {
		return
	}
	ss.saveMu.Lock()
	defer ss.saveMu.Unlock()
	ss.mu.Lock()
	doc := persistedSchedSends{Items: make([]ScheduledSend, 0, len(ss.items))}
	for _, e := range ss.items {
		doc.Items = append(doc.Items, e.info)
	}
	ss.mu.Unlock()
	data, err := json.Marshal(doc)
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(ss.File), 0o755); err != nil {
		return
	}
	tmp := ss.File + ".tmp"
	if os.WriteFile(tmp, data, 0o600) != nil {
		return
	}
	_ = os.Rename(tmp, ss.File)
}

// Load restores the sends kept in File; one already due goes out shortly
// after boot, once herdr has had a moment to come up.
func (ss *SendScheduler) Load() {
	if ss == nil || ss.File == "" {
		return
	}
	raw, err := os.ReadFile(ss.File)
	if err != nil {
		return
	}
	var doc persistedSchedSends
	if json.Unmarshal(raw, &doc) != nil {
		return
	}
	nowMs := ss.now().UnixMilli()
	ss.mu.Lock()
	if ss.items == nil {
		ss.items = map[string]*schedSendEntry{}
	}
	for _, it := range doc.Items {
		if it.PaneID == "" || strings.TrimSpace(it.Text) == "" || it.At <= 0 {
			continue
		}
		if it.CreatedAt <= 0 {
			it.CreatedAt = it.At
		}
		d := time.Duration(it.At-nowMs) * time.Millisecond
		if d < schedSendBootDelay {
			d = schedSendBootDelay
		}
		e := &schedSendEntry{info: it}
		ss.items[it.PaneID] = e
		ss.armLocked(it.PaneID, e, d)
	}
	ss.mu.Unlock()
}

// StopAll stops every timer; the sends stay on disk for the next start.
func (ss *SendScheduler) StopAll() {
	if ss == nil {
		return
	}
	ss.mu.Lock()
	for id, e := range ss.items {
		if e.stop != nil {
			e.stop()
		}
		delete(ss.items, id)
	}
	ss.mu.Unlock()
	ss.saveMu.Lock() // an in-flight save finishes first
	ss.saveMu.Unlock()
}
