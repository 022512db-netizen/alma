package bun

import (
	"context"
	"net/http"
	"sync"

	"github.com/coder/websocket"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// subscriber is one /ws/bun/<id> socket: an unbounded queue, as ws.send
// buffers without limit.
type subscriber struct {
	mu   sync.Mutex
	q    [][]byte
	wake chan struct{}
}

func newSubscriber() *subscriber { return &subscriber{wake: make(chan struct{}, 1)} }

func (c *subscriber) send(msg []byte) {
	c.mu.Lock()
	c.q = append(c.q, msg)
	c.mu.Unlock()
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

func (c *subscriber) take() [][]byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	q := c.q
	c.q = nil
	return q
}

// Owns reports whether the execution id is one of these (running, or
// finished and still kept); /ws/bun/<id> for any other id goes to Node.
func (s *Sandbox) Owns(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.init()
	return s.active[id] != nil || s.doneSession(id) != nil
}

// ServeWS is the /ws/bun/<id> branch of Node's connection handler
// (subscribeToOutput): a running execution's output from now on and its
// exit, or a finished one's exit. The socket stays open until the client
// closes it; what it sends is ignored.
func (s *Sandbox) ServeWS(w http.ResponseWriter, r *http.Request, id string) {
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		InsecureSkipVerify: true,
		CompressionMode:    websocket.CompressionDisabled,
	})
	if err != nil {
		return
	}
	conn.SetReadLimit(100 << 20)
	sub := newSubscriber()
	s.mu.Lock()
	s.init()
	var ex *execution
	if ex = s.active[id]; ex != nil {
		ex.subs[sub] = struct{}{}
	} else if sess := s.doneSession(id); sess != nil && sess.result != nil {
		sub.send(frame("exit", jsonx.MarshalString(sess.result)))
	}
	s.mu.Unlock()

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-ctx.Done():
				return
			case <-sub.wake:
			}
			for _, m := range sub.take() {
				if conn.Write(ctx, websocket.MessageText, m) != nil {
					return
				}
			}
		}
	}()
	for {
		if _, _, err := conn.Read(context.Background()); err != nil {
			break
		}
	}
	if ex != nil {
		s.mu.Lock()
		delete(ex.subs, sub)
		s.mu.Unlock()
	}
	cancel()
	<-done
	_ = conn.CloseNow()
}
