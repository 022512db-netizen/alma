// Package idempotent runs a keyed request once. A phone that sends a
// prompt and loses its tunnel before the answer comes back cannot tell
// whether the computer got it; it sends the same request again on the
// next link with the same X-Alma-Idempotency-Key, and this cache answers
// the retry with the first run's response instead of running it twice (an
// agent given the same prompt twice does the work twice). A retry that
// arrives while the first run is still going waits for it.
//
// Mirrors electron/idempotent-requests.ts.
package idempotent

import (
	"bytes"
	"context"
	"net/http"
	"sync"
	"time"
)

// Header names the request; the phone makes one per send and keeps it
// across retries.
const Header = "X-Alma-Idempotency-Key"

// ReplayHeader marks a response served from the cache.
const ReplayHeader = "X-Alma-Idempotent-Replay"

const (
	defaultTTL = 10 * time.Minute
	defaultMax = 512
	maxKeyLen  = 200
	// A response larger than this is passed through, not kept: the keyed
	// calls are small JSON answers, and a retry of a big one runs again.
	maxBodyBytes = 1 << 20
)

// Applies: the request carries a usable key and can change something.
func Applies(r *http.Request) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	}
	k := r.Header.Get(Header)
	return k != "" && len(k) <= maxKeyLen
}

type entry struct {
	done   chan struct{}
	status int
	header http.Header
	body   []byte
	// kept: the response fit and can be replayed.
	kept bool
	at   time.Time
}

// Cache holds finished and running keyed requests for a while.
type Cache struct {
	mu  sync.Mutex
	m   map[string]*entry
	TTL time.Duration
	Max int
	Now func() time.Time
}

// Default is the server's cache.
var Default = New()

func New() *Cache {
	return &Cache{m: map[string]*entry{}, TTL: defaultTTL, Max: defaultMax, Now: time.Now}
}

// Serve runs next for the first request with this key and replays its
// response to every later one. The first run is not cancelled when its
// caller goes away: the caller's retry is waiting for its outcome.
func (c *Cache) Serve(w http.ResponseWriter, r *http.Request, next http.Handler) {
	key := r.Method + " " + r.URL.Path + " " + r.Header.Get(Header)
	c.mu.Lock()
	c.sweepLocked()
	e := c.m[key]
	if e == nil {
		e = &entry{done: make(chan struct{})}
		c.m[key] = e
		c.mu.Unlock()
		c.run(w, r, next, key, e)
		return
	}
	c.mu.Unlock()
	select {
	case <-e.done:
	case <-r.Context().Done():
		return
	}
	if !e.kept {
		// Too big to keep: run it again rather than answer nothing.
		next.ServeHTTP(w, r)
		return
	}
	h := w.Header()
	for k, v := range e.header {
		h[k] = v
	}
	h.Set(ReplayHeader, "1")
	w.WriteHeader(e.status)
	_, _ = w.Write(e.body)
}

func (c *Cache) run(w http.ResponseWriter, r *http.Request, next http.Handler, key string, e *entry) {
	rec := &recorder{header: http.Header{}, status: http.StatusOK}
	finished := false
	defer func() {
		if !finished {
			// next panicked: the waiting retries get a 500, not a hang.
			e.status, e.header, e.kept = http.StatusInternalServerError, http.Header{}, true
		}
		c.mu.Lock()
		e.at = c.Now()
		c.mu.Unlock()
		close(e.done)
	}()
	next.ServeHTTP(rec, r.WithContext(context.WithoutCancel(r.Context())))
	finished = true
	e.status, e.header = rec.status, rec.header.Clone()
	e.kept = !rec.overflow
	if e.kept {
		e.body = rec.body.Bytes()
	}
	h := w.Header()
	for k, v := range rec.header {
		h[k] = v
	}
	w.WriteHeader(rec.status)
	_, _ = w.Write(rec.body.Bytes())
}

func (c *Cache) sweepLocked() {
	now := c.Now()
	for k, e := range c.m {
		if !e.at.IsZero() && now.Sub(e.at) > c.TTL {
			delete(c.m, k)
		}
	}
	if len(c.m) <= c.Max {
		return
	}
	// Over the cap: drop the oldest finished ones.
	for len(c.m) > c.Max {
		var oldK string
		var old time.Time
		for k, e := range c.m {
			if e.at.IsZero() {
				continue
			}
			if oldK == "" || e.at.Before(old) {
				oldK, old = k, e.at
			}
		}
		if oldK == "" {
			return
		}
		delete(c.m, oldK)
	}
}

// recorder buffers a response. Past maxBodyBytes it still buffers (the
// first caller gets it whole) but marks it too big to keep.
type recorder struct {
	header   http.Header
	status   int
	wrote    bool
	body     bytes.Buffer
	overflow bool
}

func (r *recorder) Header() http.Header { return r.header }

func (r *recorder) WriteHeader(code int) {
	if r.wrote {
		return
	}
	r.wrote = true
	r.status = code
}

func (r *recorder) Write(p []byte) (int, error) {
	if !r.wrote {
		r.WriteHeader(http.StatusOK)
	}
	if r.body.Len()+len(p) > maxBodyBytes {
		r.overflow = true
	}
	return r.body.Write(p)
}

// Flush: a handler that flushes as it goes still works; the response
// goes out whole at the end.
func (r *recorder) Flush() {}
