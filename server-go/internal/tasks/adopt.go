package tasks

import (
	"encoding/json"
	"log"
	"regexp"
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

// loneSurrogate: JSON.stringify escapes only lone surrogates, which Go's
// decoder would turn into U+FFFD, so such a record is left to Node.
var loneSurrogate = regexp.MustCompile(`\\u[dD][89a-fA-F]`)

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
	full, ok := decodeRecord(cur.text)
	if !ok {
		m.mu.Unlock()
		return nil, false
	}
	list, ok := decodeRecord(cur.listText)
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

func decodeRecord(text string) (*jsjson.Object, bool) {
	if loneSurrogate.MatchString(text) {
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
	full, ok1 := decodeRecord(text)
	list, ok2 := decodeRecord(listText)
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
