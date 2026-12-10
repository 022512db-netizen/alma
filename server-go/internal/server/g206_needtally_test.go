package server

import (
	"bytes"
	"fmt"
	"log"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/alma/server-go/internal/nodechild"
)

// syncBuf is a log sink the test reads while needs may log.
type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (w *syncBuf) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.Write(p)
}

func (w *syncBuf) count(sub string) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return strings.Count(w.b.String(), sub)
}

func captureLog(t *testing.T) *syncBuf {
	t.Helper()
	w := &syncBuf{}
	out, flags := log.Writer(), log.Flags()
	log.SetOutput(w)
	t.Cleanup(func() { log.SetOutput(out); log.SetFlags(flags) })
	return w
}

func TestG206NeedTally(t *testing.T) {
	t.Setenv("ALMA_GO_NEED_TALLY", "")
	w := captureLog(t)
	var wakes []string
	s := &Server{Child: nodechild.New(nodechild.Config{Lazy: true, Logf: func(f string, a ...any) { wakes = append(wakes, fmt.Sprintf(f, a...)) }})}

	// Idle: the first need wakes Node and is not tallied.
	if !s.lazyWants() {
		t.Fatal("idle lazy child: lazyWants = false")
	}
	s.need("proxy GET /api/a")
	if len(wakes) != 1 || wakes[0] != "[GoLazy] wake proxy GET /api/a" {
		t.Fatalf("wakes = %q", wakes)
	}
	if n := w.count("Node also needed"); n != 0 {
		t.Fatalf("the waking need was tallied (%d)", n)
	}

	// Up: each later reason once.
	if !s.lazyWants() {
		t.Fatal("woken child, tally open: lazyWants = false")
	}
	s.need("proxy GET /api/a")
	s.need("proxy GET /api/b")
	s.need("proxy GET /api/b")
	s.need("bridge nodebridge.(*Client).X <- server.f")
	if n := w.count("[GoLazy] Node also needed: proxy GET /api/a\n"); n != 1 {
		t.Errorf("/api/a logged %d times, want 1", n)
	}
	if n := w.count("[GoLazy] Node also needed: proxy GET /api/b\n"); n != 1 {
		t.Errorf("/api/b logged %d times, want 1", n)
	}
	if n := w.count("[GoLazy] Node also needed: bridge nodebridge.(*Client).X <- server.f\n"); n != 1 {
		t.Errorf("bridge logged %d times, want 1", n)
	}
	if len(wakes) != 1 {
		t.Errorf("later needs logged a wake: %q", wakes)
	}

	// The cap: needTallyMax reasons in all, then nothing, and lazyWants is
	// off again for a woken child.
	for i := 0; i < needTallyMax+10; i++ {
		s.need(fmt.Sprintf("proxy GET /api/n%d", i))
	}
	if n := w.count("Node also needed"); n != needTallyMax {
		t.Errorf("logged %d reasons, want the cap %d", n, needTallyMax)
	}
	if s.lazyWants() {
		t.Error("full tally: lazyWants = true for a woken child")
	}
}

func TestG206NeedTallyOff(t *testing.T) {
	t.Setenv("ALMA_GO_NEED_TALLY", "0")
	w := captureLog(t)
	s := &Server{Child: nodechild.New(nodechild.Config{Lazy: true, Logf: func(string, ...any) {}})}
	s.need("proxy GET /api/a")
	if s.lazyWants() {
		t.Error("kill switch: lazyWants = true for a woken child")
	}
	s.need("proxy GET /api/b")
	if n := w.count("Node also needed"); n != 0 {
		t.Errorf("kill switch: %d reasons logged", n)
	}

	// Not lazy: nothing to tally.
	t.Setenv("ALMA_GO_NEED_TALLY", "")
	e := &Server{Child: nodechild.New(nodechild.Config{Logf: func(string, ...any) {}})}
	if e.lazyWants() {
		t.Error("eager child: lazyWants = true")
	}
	e.need("proxy GET /api/c")
	if n := w.count("Node also needed"); n != 0 {
		t.Errorf("eager child: %d reasons logged", n)
	}
}
