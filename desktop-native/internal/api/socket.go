package api

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// Event is one /ws/threads frame.
type Event struct {
	Type      string          `json:"type"`
	Data      json.RawMessage `json:"data"`
	Timestamp string          `json:"timestamp,omitempty"`
	// ThemeName is a /ws/settings theme_preview's top-level themeName.
	ThemeName json.RawMessage `json:"themeName,omitempty"`
}

// ThreadID returns data.threadId ?? data.id.
func (e Event) ThreadID() string {
	var d struct {
		ThreadID string `json:"threadId"`
		ID       string `json:"id"`
	}
	_ = json.Unmarshal(e.Data, &d)
	if d.ThreadID != "" {
		return d.ThreadID
	}
	return d.ID
}

// Socket keeps /ws/threads open with backoff (1s → 8s). OnEvent runs on the
// socket goroutine; OnConnect fires after every (re)connect so the caller can
// refetch (the server may drop streaming frames under backpressure).
type Socket struct {
	URL       string
	OnEvent   func(Event)
	OnConnect func()
	OnClose   func(error)

	mu     sync.Mutex
	conn   *websocket.Conn
	cancel context.CancelFunc
	kick   chan struct{}
	// sessions counts the connections made; Session reports the live one.
	sessions uint64
}

func (s *Socket) kickCh() chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.kick == nil {
		s.kick = make(chan struct{}, 1)
	}
	return s.kick
}

// Kick wakes a disconnected socket out of its reconnect backoff immediately
// (and closes a wedged connection so the next dial runs at once).
func (s *Socket) Kick() {
	ch := s.kickCh()
	s.mu.Lock()
	c := s.conn
	s.mu.Unlock()
	if c != nil {
		c.CloseNow()
	}
	select {
	case ch <- struct{}{}:
	default:
	}
}

// Session is the live connection's number (0 while down). A frame written
// on a connection that is still up has reached the server: one that sees a
// later number went through a reconnect, where it may have been lost.
func (s *Socket) Session() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conn == nil {
		return 0
	}
	return s.sessions
}

// Run connects until ctx is done.
func (s *Socket) Run(ctx context.Context) {
	ctx, cancel := context.WithCancel(ctx)
	s.mu.Lock()
	s.cancel = cancel
	s.mu.Unlock()
	kick := s.kickCh()
	backoff := time.Second
	for ctx.Err() == nil {
		err := s.session(ctx)
		if s.OnClose != nil {
			s.OnClose(err)
		}
		if ctx.Err() != nil {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-kick:
			backoff = time.Second
			continue
		case <-time.After(backoff):
		}
		if backoff < 8*time.Second {
			backoff *= 2
		}
	}
}

func (s *Socket) session(ctx context.Context) error {
	dctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	c, _, err := websocket.Dial(dctx, s.URL, nil)
	cancel()
	if err != nil {
		return err
	}
	c.SetReadLimit(64 << 20)
	s.mu.Lock()
	s.conn = c
	s.sessions++
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.conn = nil
		s.mu.Unlock()
		c.CloseNow()
	}()
	if s.OnConnect != nil {
		s.OnConnect()
	}
	for {
		_, data, err := c.Read(ctx)
		if err != nil {
			return err
		}
		var ev Event
		if json.Unmarshal(data, &ev) != nil || ev.Type == "" {
			continue
		}
		if s.OnEvent != nil {
			s.OnEvent(ev)
		}
	}
}

// ErrNotConnected is returned by Send while the socket is down.
var ErrNotConnected = &Error{Status: 0, Message: "thread socket not connected"}

// Send writes {"type": typ, "data": data}.
func (s *Socket) Send(ctx context.Context, typ string, data any) error {
	if Gb1OnSend != nil {
		Gb1OnSend(s, typ, data)
	}
	s.mu.Lock()
	c := s.conn
	s.mu.Unlock()
	if c == nil {
		return ErrNotConnected
	}
	b, err := json.Marshal(map[string]any{"type": typ, "data": data})
	if err != nil {
		return err
	}
	wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return c.Write(wctx, websocket.MessageText, b)
}

// SendRaw writes v as is (frames whose fields are not under "data").
func (s *Socket) SendRaw(ctx context.Context, v any) error {
	s.mu.Lock()
	c := s.conn
	s.mu.Unlock()
	if c == nil {
		return ErrNotConnected
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return c.Write(wctx, websocket.MessageText, b)
}

// Close stops the socket.
func (s *Socket) Close() {
	s.mu.Lock()
	if s.cancel != nil {
		s.cancel()
	}
	s.mu.Unlock()
}
