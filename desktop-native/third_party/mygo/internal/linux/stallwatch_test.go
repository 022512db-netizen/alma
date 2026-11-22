//go:build linux && (amd64 || arm64)

package linux

import (
	"bytes"
	"log"
	"os"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// TestStallWatch: a main loop that keeps turning logs nothing; one held up
// for over a second logs the stall while it lasts, and its length after.
func TestStallWatch(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := load(); err != nil {
		t.Skip("no GTK here:", err)
	}
	var out syncBuf
	log.SetOutput(&out)
	defer log.SetOutput(os.Stderr)
	spin := func(d time.Duration) {
		for end := time.Now().Add(d); time.Now().Before(end); {
			gMainContextIteration(0, false)
			time.Sleep(10 * time.Millisecond)
		}
	}
	startStallWatch()
	spin(1500 * time.Millisecond)
	if s := out.String(); s != "" {
		t.Fatalf("a turning loop logged:\n%s", s)
	}
	time.Sleep(1200 * time.Millisecond) // the "main thread" is busy
	if s := out.String(); !strings.Contains(s, "mygo: main thread busy for") || !strings.Contains(s, "goroutine 1 [") {
		t.Fatalf("no stall logged while it lasted:\n%s", s)
	}
	spin(600 * time.Millisecond)
	s := out.String()
	if !strings.Contains(s, "mygo: main thread was blocked for") {
		t.Fatalf("the stall's length was not logged:\n%s", s)
	}
	if n := strings.Count(s, "main thread busy for"); n != 1 {
		t.Fatalf("one stall logged %d times:\n%s", n, s)
	}
}
