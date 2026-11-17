package threadshttp

import (
	"errors"
	"math"
	"net/url"
	"strconv"
)

// The window onto a thread's active path (electron/threadWindow.ts):
//
//	GET /api/threads/:id?tail=N               the last N path messages
//	GET /api/threads/:id?before=<id>&limit=N  the N path messages before <id>
//
// Without either parameter the read is the whole path, as before.

const threadWindowMax = 2000

var errWindowGone = errors.New("window anchor is no longer on the thread path")

type threadWindowReq struct {
	tail   int
	before string
	limit  int
}

func clampWindow(n int) int { return max(1, min(threadWindowMax, n)) }

// parseThreadWindow is parseThreadWindow: nil for the whole path.
func parseThreadWindow(q url.Values) *threadWindowReq {
	num := func(v string) int {
		f, err := strconv.ParseFloat(v, 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || f <= 0 {
			return 0
		}
		return clampWindow(int(math.Min(f, threadWindowMax)))
	}
	if b := q.Get("before"); b != "" {
		l := num(q.Get("limit"))
		if l == 0 {
			l = 200
		}
		return &threadWindowReq{before: b, limit: l}
	}
	if t := num(q.Get("tail")); t > 0 {
		return &threadWindowReq{tail: t}
	}
	return nil
}

// slice is windowActivePath: the window's ids and the path index of the
// first; ok false when the before-anchor is not on the path.
func (w *threadWindowReq) slice(path []string) (ids []string, offset int, ok bool) {
	if w.before != "" {
		end := -1
		for i, id := range path {
			if id == w.before {
				end = i
				break
			}
		}
		if end < 0 {
			return nil, 0, false
		}
		start := max(0, end-clampWindow(w.limit))
		return path[start:end], start, true
	}
	start := max(0, len(path)-clampWindow(w.tail))
	return path[start:], start, true
}
