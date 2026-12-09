package herdrtranscript

import (
	"bytes"
	"io"
	"os"
	"sync"
)

// line-scan.ts: reading a transcript that keeps growing, a line at a time.
// A Claude Code session's JSONL runs to gigabytes; a scan reads what was
// added since it last read, a little at once and more in the background a
// chunk at a time, while the caller makes do without it.

const (
	// lineChunk is CHUNK: how much a scan reads at a time.
	lineChunk = 4 << 20
	// readAtOnce is READ_AT_ONCE: at most this much is read on the
	// caller's own turn; more in the background.
	readAtOnce = 8 << 20
)

// lineScan is a LineScan: one file's scan and the state its lines built.
type lineScan[S any] struct {
	offset int64
	// rest is the line still being read, and restAt where it starts.
	rest   []byte
	restAt int64
	// midLine: the scan began mid-line, so what comes before the first
	// newline is not a line.
	midLine bool
	state   S
	// ready: read up to the end once, so the state is whole.
	ready bool
	// reading is closed when the read in the background is over.
	reading chan struct{}
}

// lineScans is a scan cache (the Map of line-scan.ts), its files in the
// order they were first scanned; one mutex guards every scan's state.
type lineScans[S any] struct {
	mu     sync.Mutex
	m      map[string]*lineScan[S]
	order  []string
	fresh  func() S
	onLine func(s S, line []byte, at int64)
	// startAt is ScanOptions.startAt: where a new scan of a file this long
	// begins (a line start, or mid-line).
	startAt func(f *os.File, size int64) int64
}

func newLineScans[S any](fresh func() S, onLine func(S, []byte, int64)) *lineScans[S] {
	return &lineScans[S]{m: map[string]*lineScan[S]{}, fresh: fresh, onLine: onLine}
}

func (c *lineScans[S]) set(file string, s *lineScan[S]) {
	if _, ok := c.m[file]; !ok {
		c.order = append(c.order, file)
	}
	c.m[file] = s
}

func (c *lineScans[S]) del(file string) {
	if _, ok := c.m[file]; !ok {
		return
	}
	delete(c.m, file)
	for i, f := range c.order {
		if f == file {
			c.order = append(c.order[:i:i], c.order[i+1:]...)
			break
		}
	}
}

// trim lets the oldest file go once there are more than limit.
func (c *lineScans[S]) trim(limit int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.order) > limit {
		c.del(c.order[0])
	}
}

// scan is scanLines: it reads the file up to its end and calls use with the
// state, under the cache's lock. False, and use is not called, while the
// file is first being read in the background or can't be read; a scan read
// whole once is used while a later stretch is read in the background.
func (c *lineScans[S]) scan(file string, use func(S)) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.m[file]
	given := func(s *lineScan[S]) bool {
		if s == nil || !s.ready {
			return false
		}
		if use != nil {
			use(s.state)
		}
		return true
	}
	if s != nil && s.reading != nil {
		return given(s)
	}
	f, err := os.Open(file)
	if err != nil {
		return false
	}
	defer f.Close()
	fail := func() bool { return given(c.m[file]) }
	sz, err := size(f)
	if err != nil {
		return fail()
	}
	// A file that shrank was written anew: read it from the start.
	if s == nil || sz < s.offset {
		var from int64
		if c.startAt != nil {
			from = c.startAt(f, sz)
		}
		s = &lineScan[S]{offset: from, restAt: from, midLine: from > 0, state: c.fresh()}
		c.set(file, s)
	}
	if sz-s.offset > readAtOnce {
		c.readInBackground(file, s)
		return given(s)
	}
	buf := make([]byte, min(lineChunk, max(sz-s.offset, 0)))
	for s.offset < sz {
		n, err := f.ReadAt(buf[:min(int64(len(buf)), sz-s.offset)], s.offset)
		if n > 0 {
			s.fold(buf[:n], c.onLine)
		}
		if err != nil && err != io.EOF {
			return fail()
		}
		if n <= 0 {
			break
		}
	}
	s.ready = true
	return given(s)
}

// settled is scanSettled: it returns once the file's background read (if
// any) is over.
func (c *lineScans[S]) settled(file string) {
	c.mu.Lock()
	var done chan struct{}
	if s := c.m[file]; s != nil {
		done = s.reading
	}
	c.mu.Unlock()
	if done != nil {
		<-done
	}
}

// readInBackground reads the rest of the file into s a chunk at a time,
// holding the lock only to fold each chunk in. Called with c.mu held.
func (c *lineScans[S]) readInBackground(file string, s *lineScan[S]) {
	done := make(chan struct{})
	s.reading = done
	go func() {
		defer func() {
			c.mu.Lock()
			s.reading = nil
			c.mu.Unlock()
			close(done)
		}()
		f, err := os.Open(file)
		if err != nil {
			return // the next read tries again from where this one stopped
		}
		defer f.Close()
		buf := make([]byte, lineChunk)
		for {
			c.mu.Lock()
			current, offset := c.m[file] == s, s.offset
			c.mu.Unlock()
			if !current {
				return
			}
			sz, err := size(f)
			if err != nil {
				return
			}
			if sz < offset {
				// Written anew: the next read starts over.
				c.mu.Lock()
				if c.m[file] == s {
					c.del(file)
				}
				c.mu.Unlock()
				return
			}
			if offset >= sz {
				break
			}
			n, err := f.ReadAt(buf[:min(lineChunk, sz-offset)], offset)
			if n > 0 {
				c.mu.Lock()
				s.fold(buf[:n], c.onLine)
				c.mu.Unlock()
			}
			if err != nil && err != io.EOF {
				return
			}
			if n <= 0 {
				break
			}
		}
		c.mu.Lock()
		s.ready = true
		c.mu.Unlock()
	}()
}

// fold hands the whole lines in chunk (read at the scan's offset) to onLine,
// and moves the offset past it.
func (s *lineScan[S]) fold(chunk []byte, onLine func(S, []byte, int64)) {
	base := s.offset
	s.offset += int64(len(chunk))
	start := 0
	for {
		nl := bytes.IndexByte(chunk[start:], '\n')
		if nl < 0 {
			break
		}
		nl += start
		line, at := chunk[start:nl], base+int64(start)
		if len(s.rest) > 0 {
			line, at = append(s.rest, line...), s.restAt
		}
		s.rest = nil
		start = nl + 1
		if s.midLine {
			s.midLine = false
			continue
		}
		if len(line) > 0 {
			onLine(s.state, line, at)
		}
	}
	if start < len(chunk) {
		if len(s.rest) == 0 {
			s.restAt = base + int64(start)
		}
		// A copy: the chunk's buffer is read into again.
		s.rest = append(s.rest, chunk[start:]...)
	}
}
