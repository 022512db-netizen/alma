package threadshttp

import (
	"bytes"
	"hash/maphash"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// A phone reads the chat list again on every return to the app and every
// reconnect. It holds the last one and asks with its ETag, so a list
// nobody touched is an empty 304; but one chat that moved was the whole
// list again: 1.2 MB of JSON for 1,936 chats, 102 KB of a phone's network,
// read and rebuilt on the phone while the person already scrolled
// (postmortem/419).
//
// With `delta=1` the client says it can take the difference: the server
// keeps a hash of every row of the last lists it sent, and when the one
// the client holds (If-None-Match) is among them it answers
//
//	{"delta":1,"base":"<held etag>","count":1936,"gone":[7],"rows":[[0,{…}]]}
//
// — drop the held list's rows at `gone`, put each of `rows` at its index,
// and it is the full list, whose ETag the answer carries. A server without
// this ignores the parameter and sends the array, and so does this one
// whenever it can't do better.

// keptLists is how many sent lists are remembered: a few phones, each a
// few returns behind. One is 8 bytes a chat.
const keptLists = 16

type sentLists struct {
	mu   sync.Mutex
	kept []sentList // the least recently used first
}

type sentList struct {
	etag string
	rows []uint64
}

var listSeed = maphash.MakeSeed()

// find is the rows of the list sent with etag, nil when it isn't kept.
func (l *sentLists) find(etag string) []uint64 {
	if etag == "" {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for i, s := range l.kept {
		if s.etag == etag {
			l.kept = append(slices.Delete(l.kept, i, i+1), s)
			return s.rows
		}
	}
	return nil
}

func (l *sentLists) keep(etag string, rows []uint64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, s := range l.kept {
		if s.etag == etag {
			return
		}
	}
	if len(l.kept) >= keptLists {
		l.kept = slices.Delete(l.kept, 0, len(l.kept)-keptLists+1)
	}
	l.kept = append(l.kept, sentList{etag, rows})
}

// sendList is httpx.JSON for the list, or its difference from the one the
// client holds.
func (s *Service) sendList(w http.ResponseWriter, r *http.Request, rows []any) {
	b := httpx.Buffer()
	defer httpx.PutBuffer(b)
	// Each row's end; the array's bytes are jsonx.Marshal's.
	ends := make([]int, len(rows))
	b.WriteByte('[')
	for i, v := range rows {
		if i > 0 {
			b.WriteByte(',')
		}
		jsonx.MarshalTo(b, v)
		ends[i] = b.Len()
	}
	b.WriteByte(']')
	full := b.Bytes()
	row := func(i int) []byte {
		if i == 0 {
			return full[1:ends[0]]
		}
		return full[ends[i-1]+1 : ends[i]]
	}

	const ct = "application/json; charset=utf-8"
	etag := httpx.ETag(full)
	held := strings.TrimSpace(r.Header.Get("If-None-Match"))
	if httpx.Fresh(r, http.StatusOK, etag) {
		if s.sent.find(etag) == nil {
			s.sent.keep(etag, hashRows(len(rows), row))
		}
		httpx.SendTagged(w, r, http.StatusOK, ct, etag, full)
		return
	}
	now := hashRows(len(rows), row)
	base := s.sent.find(held)
	s.sent.keep(etag, now)
	if base != nil {
		if d := listDelta(held, base, now, row, len(full)/2); d != nil {
			// The body isn't the resource the ETag names: no cache between
			// may keep it as one.
			w.Header().Set("Cache-Control", "no-store")
			httpx.SendTagged(w, r, http.StatusOK, ct, etag, d)
			return
		}
	}
	httpx.SendTagged(w, r, http.StatusOK, ct, etag, full)
}

func hashRows(n int, row func(int) []byte) []uint64 {
	out := make([]uint64, n)
	for i := range out {
		out[i] = maphash.Bytes(listSeed, row(i))
	}
	return out
}

// listDelta is the answer that turns the list with rows base into the one
// with rows now; nil when it would pass max bytes. A row that is in both
// is kept where the two lists agree on its order, which they do for every
// chat nobody touched: the list is sorted by what is in the rows.
func listDelta(etag string, base, now []uint64, row func(int) []byte, max int) []byte {
	at := make(map[uint64]int, len(base))
	for i, h := range base {
		at[h] = i
	}
	var b, in bytes.Buffer
	b.WriteString(`{"delta":1,"base":`)
	jsonx.MarshalTo(&b, etag)
	b.WriteString(`,"count":`)
	b.WriteString(strconv.Itoa(len(now)))
	b.WriteString(`,"gone":[`)
	next, gone := 0, 0
	drop := func(to int) {
		for ; next < to; next++ {
			if gone++; gone > 1 {
				b.WriteByte(',')
			}
			b.WriteString(strconv.Itoa(next))
		}
	}
	for i, h := range now {
		if j, ok := at[h]; ok && j >= next {
			drop(j)
			next = j + 1
			continue
		}
		if in.Len() > 0 {
			in.WriteByte(',')
		}
		in.WriteByte('[')
		in.WriteString(strconv.Itoa(i))
		in.WriteByte(',')
		in.Write(row(i))
		in.WriteByte(']')
		if b.Len()+in.Len() > max {
			return nil
		}
	}
	drop(len(base))
	b.WriteString(`],"rows":[`)
	b.Write(in.Bytes())
	b.WriteString(`]}`)
	if b.Len() > max {
		return nil
	}
	return b.Bytes()
}
