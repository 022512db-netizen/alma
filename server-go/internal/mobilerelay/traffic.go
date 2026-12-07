package mobilerelay

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// What this desktop sends to its phones, summed per stream for a minute and
// written to the relay log when it is a lot. "The app is slow over my relay
// and its link is full" is otherwise unanswerable: the relay sees only
// sealed frames, the phone sees only its own requests going slow.
const (
	trafficWindow = time.Minute
	// trafficLogFloor: a minute under this is not worth a line (≈ 70 kbit/s).
	trafficLogFloor = 512 * 1024
	trafficTopN     = 6
)

type trafficCount struct {
	bytes int64
	msgs  int64
}

type trafficMeter struct {
	mu    sync.Mutex
	now   func() time.Time
	log   func(level string, parts ...string)
	start time.Time
	total int64
	by    map[string]*trafficCount
}

func newTrafficMeter(log func(level string, parts ...string)) *trafficMeter {
	return &trafficMeter{now: time.Now, log: log, by: map[string]*trafficCount{}}
}

// socket counts one message from a local socket on path to a phone.
func (m *trafficMeter) socket(path string, data []byte, text bool) {
	if m == nil {
		return
	}
	key := trafficPath(path)
	if text {
		if t := messageType(data); t != "" {
			key += " " + t
		}
	}
	m.add(key, len(data))
}

// http counts one response and its body bytes to a phone.
func (m *trafficMeter) http(method, path string, n int) {
	if m == nil {
		return
	}
	m.addCount(method+" "+trafficPath(path), n, 1)
}

// httpReq counts one HTTP response (called once on hres) without adding body
// bytes, paired with httpChunk so ×N reflects requests instead of 32 KB chunks.
func (m *trafficMeter) httpReq(method, path string) {
	if m == nil {
		return
	}
	m.addCount(method+" "+trafficPath(path), 0, 1)
}

// httpChunk adds response body bytes for a request already counted by httpReq.
func (m *trafficMeter) httpChunk(method, path string, n int) {
	if m == nil || n <= 0 {
		return
	}
	m.addCount(method+" "+trafficPath(path), n, 0)
}

func (m *trafficMeter) add(key string, n int) {
	m.addCount(key, n, 1)
}

func (m *trafficMeter) addCount(key string, n int, msgs int64) {
	m.mu.Lock()
	now := m.now()
	if m.start.IsZero() {
		m.start = now
	}
	var line string
	if el := now.Sub(m.start); el >= trafficWindow {
		line = m.summaryLocked(el)
		m.start, m.total, m.by = now, 0, map[string]*trafficCount{}
	}
	c := m.by[key]
	if c == nil {
		c = &trafficCount{}
		m.by[key] = c
	}
	c.bytes += int64(n)
	c.msgs += msgs
	m.total += int64(n)
	m.mu.Unlock()
	if line != "" && m.log != nil {
		m.log("log", line)
	}
}

func (m *trafficMeter) summaryLocked(el time.Duration) string {
	if m.total < trafficLogFloor {
		return ""
	}
	keys := make([]string, 0, len(m.by))
	for k := range m.by {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return m.by[keys[i]].bytes > m.by[keys[j]].bytes })
	parts := make([]string, 0, trafficTopN+1)
	for i, k := range keys {
		if i == trafficTopN {
			parts = append(parts, fmt.Sprintf("%d more", len(keys)-i))
			break
		}
		c := m.by[k]
		parts = append(parts, fmt.Sprintf("%s %s ×%d", k, humanBytes(c.bytes), c.msgs))
	}
	secs := el.Seconds()
	return fmt.Sprintf("traffic to phones, last %.0fs: %s (%s/s) — %s", secs, humanBytes(m.total), humanBytes(int64(float64(m.total)/secs)), strings.Join(parts, " · "))
}

// trafficPath drops the query and folds id-like segments, so one key covers
// every thread's GET /api/threads/<id>.
func trafficPath(p string) string {
	if i := strings.IndexAny(p, "?#"); i >= 0 {
		p = p[:i]
	}
	segs := strings.Split(p, "/")
	for i, s := range segs {
		if looksLikeID(s) {
			segs[i] = ":id"
		}
	}
	return strings.Join(segs, "/")
}

func looksLikeID(s string) bool {
	if len(s) < 12 {
		return false
	}
	digits := 0
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
			digits++
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r == '-', r == '_':
		default:
			return false
		}
	}
	return digits > 0
}

// messageType is the "type" of a {"type":"…",…} socket message, read off
// its head without decoding the rest.
func messageType(data []byte) string {
	const head = `{"type":"`
	if len(data) < len(head) || string(data[:len(head)]) != head {
		return ""
	}
	rest := data[len(head):]
	for i, b := range rest {
		if b == '"' {
			if i == 0 || i > 48 {
				return ""
			}
			return string(rest[:i])
		}
		if i > 48 {
			return ""
		}
	}
	return ""
}

func humanBytes(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f KB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}
