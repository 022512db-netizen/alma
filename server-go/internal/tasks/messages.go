package tasks

import (
	"log"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

// AppendMessage is appendTaskMessage on Go's copy (G32c): the entry
// {role, content, timestamp: at} pushed on the record's messages (made when
// it has none), updatedAt set to at, and the entry's line appended to
// logs/<id>.jsonl when Go stores the records. false: the copy holds no such
// record, or one Go cannot reproduce (nothing is written, as
// appendTaskMessage does for a task it does not know).
func (m *Mirror) AppendMessage(id, role, content, at string) bool {
	if m == nil || id == "" {
		return false
	}
	entry := jsjson.Obj("role", role, "content", content, "timestamp", at)
	line, err := jsjson.Marshal(entry)
	if err != nil {
		return false
	}
	m.mu.Lock()
	cur := m.recs[id]
	if cur == nil {
		m.mu.Unlock()
		return false
	}
	full, ok := decodeRecord(cur.text, m.own[id])
	if !ok {
		m.mu.Unlock()
		return false
	}
	list, ok := decodeRecord(cur.listText, m.own[id])
	if !ok {
		m.mu.Unlock()
		return false
	}
	msgs, _ := full.Get("messages")
	arr, isArr := msgs.([]any)
	if !isArr {
		arr = []any{}
	}
	full.Set("messages", append(arr, entry))
	full.Set("lastActivityAt", at)
	full.Set("updatedAt", at)
	list.Set("lastActivityAt", at)
	list.Set("updatedAt", at)
	text, err1 := jsjson.Marshal(full)
	listText, err2 := jsjson.Marshal(list)
	if err1 != nil || err2 != nil {
		m.mu.Unlock()
		return false
	}
	cur.text, cur.listText = string(text), string(listText)
	m.notify()
	m.mu.Unlock()
	if err := m.store(&push{Logs: []logLine{{ID: id, Line: string(line) + "\n"}}}); err != nil {
		log.Printf("[TaskManager] Failed to append log for %s: %v", id, err)
	}
	return true
}
