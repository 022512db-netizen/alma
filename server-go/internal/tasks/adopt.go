package tasks

import (
	"encoding/json"
	"log"
	"time"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

// Field is one key adoptTaskFields sets: V empty is undefined.
type Field struct {
	K string
	V json.RawMessage
}

// adoptWait is how long Adopt waits for a record's first push.
var adoptWait = 2 * time.Second

// Adopt is adoptTaskFields on Go's copy (G3c): base, then fields, set on the
// record in order (a new key goes last, a key already there keeps its
// place), then tasks.json written from the copy when Go stores the records.
// It answers the record afterwards; ok false (the copy is not ready or does
// not hold the record, a text Go cannot reproduce) leaves the write to Node.
//
// The keys set stay pinned over Node's pushes until one shows them: a push
// Node built before it applied the same write must not take it back.
func (m *Mirror) Adopt(id string, base, fields []Field) (*jsjson.Object, bool) {
	if m == nil || id == "" {
		return nil, false
	}
	// A record Node made a moment ago may still be on its way in the push:
	// it is waited for a short while. One not there by then goes to Node:
	// made here it could take another's place in the map's order. A start
	// (base set) makes the record when there is none.
	deadline := time.NewTimer(adoptWait)
	defer deadline.Stop()
	m.mu.Lock()
	var cur *rec
	for {
		if !m.ready {
			m.mu.Unlock()
			return nil, false
		}
		if cur = m.recs[id]; cur != nil {
			break
		}
		if len(base) > 0 {
			// The run's start (startRun): the record Go built, new to Node's
			// map too, where it goes last.
			if m.recs == nil {
				m.recs = map[string]*rec{}
			}
			cur = &rec{text: "{}", listText: "{}"}
			m.recs[id] = cur
			m.order = append(m.order, id)
			break
		}
		if m.changed == nil {
			m.changed = make(chan struct{})
		}
		ch := m.changed
		m.mu.Unlock()
		select {
		case <-ch:
		case <-deadline.C:
			return nil, false
		}
		m.mu.Lock()
	}
	full, ok := decodeRecord(cur.text, m.own[id])
	if !ok {
		m.mu.Unlock()
		return nil, false
	}
	list, ok := decodeRecord(cur.listText, m.own[id])
	if !ok {
		m.mu.Unlock()
		return nil, false
	}
	all := append(append([]Field(nil), base...), fields...)
	vals := make([]any, len(all))
	for i, f := range all {
		v := jsjson.Undefined
		if len(f.V) > 0 {
			d, err := jsjson.Decode(f.V)
			if err != nil {
				m.mu.Unlock()
				return nil, false
			}
			v = d
		}
		vals[i] = v
	}
	for i, f := range all {
		full.Set(f.K, vals[i])
		if f.K != "messages" {
			list.Set(f.K, vals[i])
		}
	}
	text, err1 := jsjson.Marshal(full)
	listText, err2 := jsjson.Marshal(list)
	if err1 != nil || err2 != nil {
		m.mu.Unlock()
		return nil, false
	}
	cur.text, cur.listText = string(text), string(listText)
	if cur.pinned == nil {
		cur.pinned, cur.pinKeys = map[string]any{}, nil
	}
	for i, f := range all {
		// Node owns the messages: it appends to them right after a start.
		if f.K != "messages" {
			if _, had := cur.pinned[f.K]; !had {
				cur.pinKeys = append(cur.pinKeys, f.K)
			}
			cur.pinned[f.K] = vals[i]
		}
	}
	if m.changed != nil {
		close(m.changed)
		m.changed = nil
	}
	m.mu.Unlock()
	if err := m.store(&push{Persist: true}); err != nil {
		log.Printf("[tasks] store: %v", err)
	}
	return full, true
}

// decodeRecord reads a record's text. One holding a lone surrogate is
// Node's (JSON.parse keeps it, Go's decoder writes U+FFFD), unless the run
// is Go's alone (owned): no Node is there to take it, and a refusal failed
// the Task while its subagent ran on (Discord: SongRenShuo).
func decodeRecord(text string, owned bool) (*jsjson.Object, bool) {
	if !owned && loneSurrogate(text) {
		return nil, false
	}
	v, err := jsjson.DecodeString(text)
	if err != nil {
		return nil, false
	}
	o, ok := v.(*jsjson.Object)
	return o, ok
}

// keepPinned lays the keys Go set and Node's push does not show yet over
// the pushed texts; once the push shows them all (or a later updatedAt),
// they are Node's again.
// Called with m.mu held.
func (r *rec) keepPinned(text, listText string) (string, string) {
	if len(r.pinned) == 0 {
		return text, listText
	}
	full, ok1 := decodeRecord(text, false)
	list, ok2 := decodeRecord(listText, false)
	if !ok1 || !ok2 {
		r.pinned = nil
		return text, listText
	}
	// A push whose updatedAt is at or past the one Go wrote was built after
	// Node took the write (and maybe changed the record since).
	if want, ok := r.pinned["updatedAt"].(string); ok {
		if got, _ := full.Get("updatedAt"); got != nil {
			if g, ok := got.(string); ok && g >= want {
				r.pinned = nil
				return text, listText
			}
		}
	}
	behind := false
	for k, v := range r.pinned {
		got, has := full.Get(k)
		if jsjson.IsUndefined(v) {
			if has && !jsjson.IsUndefined(got) {
				behind = true
			}
			continue
		}
		if !has || jsjson.MarshalString(got) != jsjson.MarshalString(v) {
			behind = true
		}
	}
	if !behind {
		r.pinned = nil
		return text, listText
	}
	// In the order Go set them: the texts come out the same every time.
	for _, k := range r.pinKeys {
		v := r.pinned[k]
		full.Set(k, v)
		if k != "messages" {
			list.Set(k, v)
		}
	}
	t, err1 := jsjson.Marshal(full)
	l, err2 := jsjson.Marshal(list)
	if err1 != nil || err2 != nil {
		return text, listText
	}
	return string(t), string(l)
}

// loneSurrogate reports a JSON text holding a \u escape of a lone
// surrogate: a low one, or a high one not followed by a low one. An escaped
// backslash is skipped whole, so \\udemy (a Windows path) or \\ud83d (code
// quoting an escape) is plain text; a well-formed pair is a character both
// decoders read the same. The old pattern took any of these for a lone
// surrogate and refused the record.
func loneSurrogate(s string) bool {
	for i := 0; i+1 < len(s); i++ {
		if s[i] != '\\' {
			continue
		}
		if s[i+1] != 'u' {
			i++
			continue
		}
		r, ok := hex4At(s, i+2)
		switch {
		case !ok:
			i++
		case r >= 0xDC00 && r <= 0xDFFF:
			return true
		case r >= 0xD800 && r <= 0xDBFF:
			if i+7 >= len(s) || s[i+6] != '\\' || s[i+7] != 'u' {
				return true
			}
			if r2, ok := hex4At(s, i+8); !ok || r2 < 0xDC00 || r2 > 0xDFFF {
				return true
			}
			i += 11
		default:
			i += 5
		}
	}
	return false
}

// hex4At is the four hex digits at s[i:], as a code unit.
func hex4At(s string, i int) (rune, bool) {
	if i+4 > len(s) {
		return 0, false
	}
	var r rune
	for _, c := range []byte(s[i : i+4]) {
		switch {
		case c >= '0' && c <= '9':
			r = r<<4 | rune(c-'0')
		case c >= 'a' && c <= 'f':
			r = r<<4 | rune(c-'a'+10)
		case c >= 'A' && c <= 'F':
			r = r<<4 | rune(c-'A'+10)
		default:
			return 0, false
		}
	}
	return r, true
}
