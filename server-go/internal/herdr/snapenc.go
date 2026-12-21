package herdr

// The decorated snapshot's JSON, written once per read. Apply needs it to
// tell whether anything changed; every whole-snapshot client sends the
// same bytes, and a delta client diffs two snapshots by comparing their
// entries' bytes. Before, each of those marshalled the 485-pane snapshot
// again (Apply once, each whole client once, each delta client twice).
//
// A snapshot is not changed after Apply (readers outside the hub's lock
// already rely on that), so its encoding is kept by pointer for the few
// snapshots still in use: the current one and the last each delta client
// sent. Anything not found here is marshalled as before.

import (
	"bytes"
	"crypto/sha256"
	"sync"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// snapEnc is one snapshot's JSON and where its parts are in it.
type snapEnc struct {
	snap *jsonx.Object
	b    []byte // jsonx.Marshal(snap)
	// vals are the top-level values' spans, by key.
	vals map[string]span
	// lists are the delta lists whose entries all have distinct ids.
	lists map[string]*encList

	// msg is {"type":"snapshot","snapshot":…}, written around b in one
	// buffer, so the message is not a second copy of the snapshot. A
	// snapshot encoded like the last one shares its msg and sum.
	msg []byte
	sum *msgSum
}

type msgSum struct {
	once sync.Once
	v    [sha256.Size]byte
}

const snapMsgHead = `{"type":"snapshot","snapshot":`

type span struct{ from, to int32 }

type encList struct {
	ids   []string
	items []span
}

func (e *snapEnc) at(s span) []byte { return e.b[s.from:s.to] }

// message is Marshal(snapshotMessage(e.snap)) and its sha256, shared by
// every whole-snapshot client; nobody writes into it.
func (e *snapEnc) message() ([]byte, [sha256.Size]byte) {
	e.sum.once.Do(func() { e.sum.v = sha256.Sum256(e.msg) })
	return e.msg, e.sum.v
}

// encodeSnapshot writes snap as jsonx.Marshal does, inside its message,
// into buf's room, noting where each top-level value and each delta-list
// entry is. size is a guess at the snapshot's length (the last one's), so
// a new buffer is not grown by doubling.
func encodeSnapshot(snap *jsonx.Object, buf []byte, size int) *snapEnc {
	if want := len(snapMsgHead) + size + size/16 + 256; cap(buf) < want {
		buf = make([]byte, 0, want)
	}
	b := bytes.NewBuffer(buf[:0])
	b.WriteString(snapMsgHead)
	// at is where b is now in the snapshot's own bytes.
	at := func() int32 { return int32(b.Len() - len(snapMsgHead)) }
	keys := snap.Keys()
	e := &snapEnc{snap: snap, vals: make(map[string]span, len(keys)), sum: &msgSum{}}
	b.WriteByte('{')
	for i, k := range keys {
		if i > 0 {
			b.WriteByte(',')
		}
		jsonx.MarshalTo(b, k)
		b.WriteByte(':')
		v := snap.Val(k)
		from := at()
		var l *encList
		if idKey := deltaListKey(k); idKey != "" {
			if list, ok := v.([]any); ok {
				if ids, ok := deltaIDs(list, idKey); ok {
					l = &encList{ids: ids, items: make([]span, len(list))}
					b.WriteByte('[')
					for j, item := range list {
						if j > 0 {
							b.WriteByte(',')
						}
						item0 := at()
						jsonx.MarshalTo(b, item)
						l.items[j] = span{item0, at()}
					}
					b.WriteByte(']')
				}
			}
		}
		if l == nil {
			jsonx.MarshalTo(b, v)
		} else {
			if e.lists == nil {
				e.lists = map[string]*encList{}
			}
			e.lists[k] = l
		}
		e.vals[k] = span{from, at()}
	}
	b.WriteByte('}')
	b.WriteByte('}')
	e.msg = b.Bytes()
	// Capped: an append to b must not write over the message's '}'.
	n := len(e.msg) - 1
	e.b = e.msg[len(snapMsgHead):n:n]
	return e
}

// snapEncs are the encodings kept, newest last. A delta client holds the
// snapshot it sent last until the next one goes out, so a few are enough;
// one not found is marshalled again, nothing worse.
var snapEncs struct {
	mu   sync.Mutex
	list [8]*snapEnc
	next int
}

func keepSnapEnc(e *snapEnc) {
	snapEncs.mu.Lock()
	snapEncs.list[snapEncs.next] = e
	snapEncs.next = (snapEncs.next + 1) % len(snapEncs.list)
	snapEncs.mu.Unlock()
}

// snapEncOf is snap's kept encoding, nil when there is none.
func snapEncOf(snap *jsonx.Object) *snapEnc {
	if snap == nil {
		return nil
	}
	snapEncs.mu.Lock()
	defer snapEncs.mu.Unlock()
	for i := range snapEncs.list {
		// Newest first: the one asked for is nearly always the latest.
		e := snapEncs.list[(snapEncs.next-1-i+2*len(snapEncs.list))%len(snapEncs.list)]
		if e != nil && e.snap == snap {
			return e
		}
	}
	return nil
}
