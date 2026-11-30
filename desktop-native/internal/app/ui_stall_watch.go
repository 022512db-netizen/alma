package app

import (
	"bytes"
	"log"
	"runtime"
	"sync"
	"time"

	"github.com/egoist/mygo"
)

// The UI thread's stall watch: once a second it asks the main thread to
// run nothing; when that has not happened within uiStallAfter, the main
// goroutine's stack goes to the log, so a "Not responding" window says
// what held it (Discord: Sloan, whose window hung for 16 s at a time
// while an agent wrote hundreds of files, with nothing in native.log to
// say why).

var (
	uiStallAfter   = 4 * time.Second
	uiStallMaxLogs = 5
	uiStallOnce    sync.Once
)

func uiStallWatchStart() {
	if !mygo.App.IsReady() {
		return
	}
	uiStallOnce.Do(func() { go uiStallWatch() })
}

func uiStallWatch() {
	logged := 0
	for logged < uiStallMaxLogs {
		time.Sleep(time.Second)
		done := make(chan struct{})
		start := time.Now()
		go func() { mygo.RunOnMain(func() {}); close(done) }()
		select {
		case <-done:
			continue
		case <-time.After(uiStallAfter):
		}
		logged++
		log.Printf("[ui-stall] the UI thread has not answered for %s; main goroutine:\n%s", uiStallAfter, uiMainStack())
		<-done
		log.Printf("[ui-stall] the UI thread answered after %s", time.Since(start).Round(100*time.Millisecond))
	}
}

// uiMainStack is goroutine 1's stack (the main goroutine, which holds the
// UI thread), from a dump of all of them.
func uiMainStack() []byte {
	buf := make([]byte, 4<<20)
	buf = buf[:runtime.Stack(buf, true)]
	for _, g := range bytes.Split(buf, []byte("\n\n")) {
		if bytes.HasPrefix(g, []byte("goroutine 1 [")) {
			return g
		}
	}
	if len(buf) > 64<<10 {
		buf = buf[:64<<10]
	}
	return buf
}
