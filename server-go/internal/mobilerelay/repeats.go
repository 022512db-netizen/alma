package mobilerelay

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

// A phone asking for the same chat over and over. pseudoyu's iPhone sent
// GET /api/threads/:id about 440,000 times in a day over the relay (13.7
// GB, up to 7,352 in one minute), on an app whose own pacing lets one
// chat's page go a few times a minute. Whatever loop asks, the Mac answers
// past repeatLimit in a minute with 429 instead of reading the chat and
// sending it again, and the relay log says which phone asked for what, so
// the loop can be found.
const (
	repeatWindow = time.Minute
	repeatLimit  = 30
)

type repeatGuard struct {
	mu      sync.Mutex
	now     func() time.Time
	log     func(level string, parts ...string)
	start   time.Time
	asked   map[string]int
	refused map[string]int
}

func newRepeatGuard(log func(level string, parts ...string)) *repeatGuard {
	return &repeatGuard{now: time.Now, log: log, asked: map[string]int{}, refused: map[string]int{}}
}

// threadPagePath: GET /api/threads/<id>, with or without a query; not its
// sub-resources.
func threadPagePath(pathOnly string) bool {
	rest, ok := strings.CutPrefix(pathOnly, "/api/threads/")
	return ok && rest != "" && !strings.Contains(rest, "/")
}

// allow reports whether a phone's request may be answered now. Only reads
// of one chat's page are counted, per phone (device) and chat.
func (g *repeatGuard) allow(method, pathOnly, device string) bool {
	if g == nil || method != "GET" || !threadPagePath(pathOnly) {
		return true
	}
	g.mu.Lock()
	now := g.now()
	var lines []string
	if g.start.IsZero() || now.Sub(g.start) >= repeatWindow {
		for key, n := range g.refused {
			lines = append(lines, fmt.Sprintf("relay: refused %d of %d reads of %s in the last minute", n, g.asked[key], describeRepeat(key)))
		}
		g.start, g.asked, g.refused = now, map[string]int{}, map[string]int{}
	}
	key := device + " " + pathOnly
	g.asked[key]++
	ok := g.asked[key] <= repeatLimit
	if !ok {
		if g.refused[key] == 0 {
			lines = append(lines, fmt.Sprintf("relay: %s read %d times within a minute; answering 429 until the minute is over", describeRepeat(key), repeatLimit+1))
		}
		g.refused[key]++
	}
	g.mu.Unlock()
	if g.log != nil {
		for _, l := range lines {
			g.log("warn", l)
		}
	}
	return ok
}

func describeRepeat(key string) string {
	device, path, _ := strings.Cut(key, " ")
	if device == "" {
		device = "unknown"
	}
	return fmt.Sprintf("GET %s by phone %s", path, shortID(device))
}
