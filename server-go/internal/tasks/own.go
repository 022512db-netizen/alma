package tasks

import (
	"sort"
	"strings"
)

// G32a: Go's copy without Node. At a launch that leaves Node idle the copy
// is seeded from tasks.json (Seed), so Go can create and change records
// (Adopt) and write the file itself. A run Go drives alone is owned (Own):
// its record is Go's, and Node's pushes leave it alone until the run ends.
// A Node woken mid-run is told the owned ids (LiveEnv) so its startup
// cleanup does not take them for records a restart cut off.

// LiveEnv lists Go's live runs to a Node child starting now
// (taskManager.ts's startup cleanup skips them).
const LiveEnv = "ALMA_GO_LIVE_TASKS"

// Record is one record as JSON.stringify(task) and the same without
// messages.
type Record struct {
	ID, Text, ListText string
}

// Seed sets the copy from tasks.json read the way loadTasks reads it, while
// no Node pushed a snapshot. It reports whether it did: a copy already
// ready (Node's snapshot, an earlier seed) is kept.
func (m *Mirror) Seed(recs []Record) bool {
	if m == nil {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ready {
		return false
	}
	m.order, m.recs = nil, map[string]*rec{}
	for _, r := range recs {
		if r.ID == "" {
			continue
		}
		if cur := m.recs[r.ID]; cur != nil {
			cur.text, cur.listText = r.Text, r.ListText // Map.set keeps the first place
			continue
		}
		m.recs[r.ID] = &rec{text: r.Text, listText: r.ListText}
		m.order = append(m.order, r.ID)
	}
	m.ready = true
	m.notify()
	return true
}

// Own marks id as a run Go drives alone (on) or done with (off); its
// record counts as running while owned.
func (m *Mirror) Own(id string, on bool) {
	if m == nil || id == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if on {
		if m.own == nil {
			m.own = map[string]bool{}
		}
		m.own[id] = true
	} else {
		delete(m.own, id)
	}
	if cur := m.recs[id]; cur != nil {
		cur.running = on
	}
	m.notify()
}

// Owned is Go's live runs, sorted.
func (m *Mirror) Owned() []string {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	ids := make([]string, 0, len(m.own))
	for id := range m.own {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// ChildEnv is LiveEnv for a Node child starting now; none when Go owns no
// run.
func (m *Mirror) ChildEnv() []string {
	ids := m.Owned()
	if len(ids) == 0 {
		return nil
	}
	return []string{LiveEnv + "=" + strings.Join(ids, ",")}
}

// notify wakes the waiters. Called with m.mu held.
func (m *Mirror) notify() {
	if m.changed != nil {
		close(m.changed)
		m.changed = nil
	}
}
