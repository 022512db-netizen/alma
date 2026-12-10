package tasks

import "sort"

// NodeRuns is the records whose background agent Node runs (running, not
// one of Go's own runs), sorted. G245: the parker leaves such a Node up.
func (m *Mirror) NodeRuns() []string {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var ids []string
	for id, r := range m.recs {
		if r.running && !m.own[id] {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return ids
}
