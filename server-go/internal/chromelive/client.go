package chromelive

import (
	"context"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// client is one socket: frames go out in order through a queue, as
// ws.send does, and buffered counts the bytes not yet written (the ws
// library's bufferedAmount).
type client struct {
	conn *websocket.Conn

	mu       sync.Mutex
	cond     *sync.Cond
	queue    [][]byte
	buffered int
	closing  bool
	code     websocket.StatusCode
	reason   string
	done     chan struct{}
}

func newClient(conn *websocket.Conn) *client {
	c := &client{conn: conn, done: make(chan struct{})}
	c.cond = sync.NewCond(&c.mu)
	go c.writeLoop()
	return c
}

// open is readyState === OPEN.
func (c *client) open() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return !c.closing
}

// bufferedAmount is the bytes queued and not yet written.
func (c *client) bufferedAmount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.buffered
}

// send queues a frame (dropped once the socket is closing).
func (c *client) send(b []byte) {
	c.mu.Lock()
	if !c.closing {
		c.queue = append(c.queue, b)
		c.buffered += len(b)
		c.cond.Signal()
	}
	c.mu.Unlock()
}

// closeAfterQueued is ws.close(code, reason): queued frames go first.
func (c *client) closeAfterQueued(code websocket.StatusCode, reason string) {
	c.mu.Lock()
	if !c.closing {
		c.closing, c.code, c.reason = true, code, reason
		c.cond.Signal()
	}
	c.mu.Unlock()
}

func (c *client) wait() { <-c.done }

func (c *client) writeLoop() {
	defer close(c.done)
	for {
		c.mu.Lock()
		for len(c.queue) == 0 && !c.closing {
			c.cond.Wait()
		}
		if len(c.queue) == 0 {
			code, reason := c.code, c.reason
			c.mu.Unlock()
			_ = c.conn.Close(code, reason)
			return
		}
		b := c.queue[0]
		c.queue = c.queue[1:]
		c.mu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		err := c.conn.Write(ctx, websocket.MessageText, b)
		cancel()
		c.mu.Lock()
		c.buffered -= len(b)
		if err != nil {
			c.closing, c.queue, c.buffered = true, nil, 0
			c.mu.Unlock()
			_ = c.conn.CloseNow()
			return
		}
		c.mu.Unlock()
	}
}
