package api

// A remote computer's Alma is reached through the relay or the LAN, and a
// long conversation is megabytes: every return to it, every reconnect,
// every thread_updated read it whole again (Discord: 羡鱼, 2.1 MB a read,
// 86 reads a minute over a 215 ms relay). The client keeps the last body
// of the reads that are taken again and again (a thread's tail, the
// thread list) with its ETag and sends If-None-Match; a body that hasn't
// changed comes back as an empty 304 and is decoded again from the copy.
// Both servers tag every JSON GET (Express's weak ETag; httpx.Send).

import (
	"container/list"
	"sync"
)

// revalidateBudget is how many bytes of bodies a client keeps.
var revalidateBudget = 32 << 20

type revalidated struct {
	path string
	tag  string
	body []byte
}

// A nil *revalidateCache keeps nothing (a Client not made by NewClient).
type revalidateCache struct {
	mu    sync.Mutex
	lru   list.List // *revalidated, most recent first
	byKey map[string]*list.Element
	bytes int
}

func (r *revalidateCache) get(path string) (tag string, body []byte) {
	if r == nil {
		return "", nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	e := r.byKey[path]
	if e == nil {
		return "", nil
	}
	r.lru.MoveToFront(e)
	v := e.Value.(*revalidated)
	return v.tag, v.body
}

func (r *revalidateCache) put(path, tag string, body []byte) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.dropLocked(path)
	if tag == "" || len(body) > revalidateBudget {
		return
	}
	if r.byKey == nil {
		r.byKey = map[string]*list.Element{}
	}
	r.byKey[path] = r.lru.PushFront(&revalidated{path, tag, body})
	r.bytes += len(body)
	for r.bytes > revalidateBudget {
		r.dropLocked(r.lru.Back().Value.(*revalidated).path)
	}
}

func (r *revalidateCache) drop(path string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.dropLocked(path)
}

func (r *revalidateCache) dropLocked(path string) {
	if e := r.byKey[path]; e != nil {
		r.bytes -= len(e.Value.(*revalidated).body)
		r.lru.Remove(e)
		delete(r.byKey, path)
	}
}
