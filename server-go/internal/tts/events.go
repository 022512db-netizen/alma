package tts

// G183: GET /api/tts/speech/events in Go. The desktop subscribes to it at
// launch (the Read Aloud toasts), and proxying it woke a lazy Node just to
// hold an event stream open. Go answers it now, as server.ts does (headers,
// retry: 3000, a ping every 25 s), and relays the events: they are all the
// speech runtime's (sherpa model downloads, MLX engine installs), which
// lives in Node, so while Node is up one upstream stream of Node's own route
// feeds every subscriber, and while it sleeps there is nothing to send.

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
)

// EventsPing is the keep-alive comment's period (server.ts' 25000 ms).
var EventsPing = 25 * time.Second

// eventsRetry is how long the relay waits before asking Node again after
// its stream ended or could not open.
var eventsRetry = 3 * time.Second

// eventHub is the subscribers and the relay feeding them.
type eventHub struct {
	mu     sync.Mutex
	subs   map[chan string]struct{}
	cancel context.CancelFunc // the relay's, while it runs
}

// subscribe adds a subscriber, starting the relay for the first one.
func (s *Service) subscribe() chan string {
	ch := make(chan string, 256)
	h := &s.events
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.subs == nil {
		h.subs = map[chan string]struct{}{}
	}
	h.subs[ch] = struct{}{}
	if h.cancel == nil {
		ctx, cancel := context.WithCancel(context.Background())
		h.cancel = cancel
		go s.relay(ctx)
	}
	return ch
}

// unsubscribe drops one, ending the relay with the last.
func (s *Service) unsubscribe(ch chan string) {
	h := &s.events
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.subs, ch)
	if len(h.subs) == 0 && h.cancel != nil {
		h.cancel()
		h.cancel = nil
	}
}

// publish sends a data line to every subscriber; one that is that far
// behind loses it.
func (s *Service) publish(line string) {
	s.noteEvent(line) // G344
	h := &s.events
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs {
		select {
		case ch <- line:
		default:
		}
	}
}

// relay copies the data lines of Node's stream while there are
// subscribers.
func (s *Service) relay(ctx context.Context) {
	for ctx.Err() == nil {
		if body, err := s.NodeEvents(ctx); err == nil {
			sc := bufio.NewScanner(body)
			sc.Buffer(make([]byte, 64*1024), 4<<20)
			for sc.Scan() {
				if line := sc.Text(); strings.HasPrefix(line, "data:") {
					s.publish(line)
				}
			}
			body.Close()
		}
		select {
		case <-ctx.Done():
		case <-time.After(eventsRetry):
		}
	}
}

// GET /api/tts/speech/events
func (s *Service) speechEvents(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	h := w.Header()
	httpx.Common(h)
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)
	rc := http.NewResponseController(w)
	write := func(s string) bool {
		if _, err := io.WriteString(w, s); err != nil {
			return false
		}
		_ = rc.Flush()
		return true
	}
	if !write("retry: 3000\n\n") {
		return nil
	}
	ch := s.subscribe()
	defer s.unsubscribe(ch)
	ping := time.NewTicker(EventsPing)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return nil
		case line := <-ch:
			if !write(line + "\n\n") {
				return nil
			}
		case <-ping.C:
			if !write(": ping\n\n") {
				return nil
			}
		}
	}
}
