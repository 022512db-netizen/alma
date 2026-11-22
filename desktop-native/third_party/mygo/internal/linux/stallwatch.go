package linux

import (
	"bytes"
	"log"
	"runtime"
	"sync"
	"time"

	"github.com/ebitengine/purego"
)

// On Wayland a main thread that stops reading the compositor's socket for
// about a second can lose the window: libwayland before 1.23 keeps a fixed
// 4 KiB buffer per client, the compositor drops a client whose buffer fills
// (pointer motion, frame callbacks), and GDK answers the broken pipe with
// _exit(1) — "Error flushing display: Broken pipe", no crash report (Discord:
// Swann). The stall watch pings the main loop twice a second and, when a
// ping waits more than stallReport, logs the main goroutine's stack while it
// is still stuck, then how long the stall lasted, so the next one names its
// culprit in native.log.

const (
	stallPing   = 500 * time.Millisecond
	stallReport = 400 * time.Millisecond
)

var (
	stallOnce     sync.Once
	stallCallback ptr
	stallMu       sync.Mutex
	stallSent     int64 // ns since stallEpoch the pending ping was queued at; 0 = none pending
	stallReported bool  // the pending ping's stall was logged
)

var stallEpoch = time.Now()

func stallNow() int64 { return int64(time.Since(stallEpoch)) }

func startStallWatch() {
	if gIdleAddFull == nil {
		return
	}
	stallOnce.Do(func() {
		stallCallback = purego.NewCallback(func(data ptr) int32 {
			stallMu.Lock()
			sent, reported := stallSent, stallReported
			stallSent, stallReported = 0, false
			stallMu.Unlock()
			if reported && sent != 0 {
				log.Printf("mygo: main thread was blocked for %v", time.Duration(stallNow()-sent).Round(time.Millisecond))
			}
			return 0 // G_SOURCE_REMOVE
		})
		go stallLoop()
	})
}

func stallLoop() {
	t := time.NewTicker(stallPing / 2)
	defer t.Stop()
	var last int64
	for range t.C {
		now := stallNow()
		stallMu.Lock()
		sent := stallSent
		if sent == 0 {
			queue := now-last >= int64(stallPing)
			if queue {
				last = now
				stallSent = now
			}
			stallMu.Unlock()
			if queue {
				gIdleAddFull(0, stallCallback, 0, 0)
			}
			continue
		}
		report := now-sent > int64(stallReport) && !stallReported
		if report {
			stallReported = true
		}
		stallMu.Unlock()
		if report {
			log.Printf("mygo: main thread busy for %v; its stack:\n%s",
				time.Duration(now-sent).Round(time.Millisecond), mainStack())
		}
	}
}

// mainStack is goroutine 1's stack: package mygo locks it to the main thread.
func mainStack() []byte {
	buf := make([]byte, 1<<20)
	buf = buf[:runtime.Stack(buf, true)]
	i := bytes.Index(buf, []byte("goroutine 1 ["))
	if i < 0 {
		return nil
	}
	s := buf[i:]
	if j := bytes.Index(s, []byte("\n\ngoroutine ")); j >= 0 {
		s = s[:j]
	}
	return s
}
