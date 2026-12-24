package server

import (
	"sync"
	"time"
)

// later returns a func that runs do once, wait after the first of a burst
// of calls. do runs on its own goroutine.
func later(wait time.Duration, do func()) func() {
	var mu sync.Mutex
	waiting := false
	return func() {
		mu.Lock()
		defer mu.Unlock()
		if waiting {
			return
		}
		waiting = true
		time.AfterFunc(wait, func() {
			// Cleared first: a change that lands while do runs is told too.
			mu.Lock()
			waiting = false
			mu.Unlock()
			do()
		})
	}
}
