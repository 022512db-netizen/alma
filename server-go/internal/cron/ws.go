package cron

import (
	"context"
	"log"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// wsClient is CronService's /ws/threads socket: it sends generate_response
// and stop_generation and reads generation events. On close it reconnects
// after 5 s (until the service stops).
type wsClient struct {
	s      *Service
	ctx    context.Context
	cancel context.CancelFunc

	mu   sync.Mutex
	conn *websocket.Conn
	open bool
	out  chan []byte
}

// connectWS is connectWebSocket (called holding the loop).
func (s *Service) connectWS() {
	if s.ws != nil {
		s.ws.close()
	}
	ctx, cancel := context.WithCancel(context.Background())
	c := &wsClient{s: s, ctx: ctx, cancel: cancel, out: make(chan []byte, 256)}
	s.ws = c
	go c.loop()
}

func (s *Service) wsOpen() bool {
	if s.ws == nil {
		return false
	}
	s.ws.mu.Lock()
	defer s.ws.mu.Unlock()
	return s.ws.open
}

// wsSend is ws.send(JSON.stringify({type, data})) on an open socket.
func (s *Service) wsSend(typ string, data any) {
	c := s.ws
	if c == nil {
		return
	}
	m := jsonx.NewObject()
	m.Set("type", typ)
	m.Set("data", data)
	b := jsonx.Marshal(m)
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.open {
		return
	}
	select {
	case c.out <- b:
	default:
		log.Printf("[CronService] WebSocket send queue full, dropping %s", typ)
	}
}

func (c *wsClient) close() {
	c.cancel()
	c.mu.Lock()
	c.open = false
	c.mu.Unlock()
}

func (c *wsClient) loop() {
	for {
		c.connectOnce()
		if c.ctx.Err() != nil {
			return
		}
		select {
		case <-c.ctx.Done():
			return
		case <-time.After(5 * time.Second):
		}
	}
}

func (c *wsClient) connectOnce() {
	url := ""
	if c.s.WSURL != nil {
		url = c.s.WSURL()
	}
	if url == "" {
		return
	}
	dctx, dcancel := context.WithTimeout(c.ctx, 10*time.Second)
	conn, _, err := websocket.Dial(dctx, url, nil)
	dcancel()
	if err != nil {
		return
	}
	conn.SetReadLimit(64 << 20)
	defer conn.CloseNow()
	c.mu.Lock()
	if c.ctx.Err() != nil {
		c.mu.Unlock()
		return
	}
	c.conn = conn
	c.open = true
	// Drop anything queued for an earlier socket: ws.send on a closed
	// socket never reached the server either.
	for len(c.out) > 0 {
		<-c.out
	}
	c.mu.Unlock()
	log.Printf("[CronService] WebSocket connected")

	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-c.ctx.Done():
				return
			case b := <-c.out:
				wctx, cancel := context.WithTimeout(c.ctx, 30*time.Second)
				err := conn.Write(wctx, websocket.MessageText, b)
				cancel()
				if err != nil {
					conn.CloseNow()
					return
				}
			}
		}
	}()
	for {
		_, data, err := conn.Read(c.ctx)
		if err != nil {
			break
		}
		msg, err := jsonx.Parse(data)
		if err != nil {
			continue
		}
		o, ok := jsonx.AsObject(msg)
		if !ok {
			continue
		}
		c.s.run(func(t *task) {
			if c.s.ws != c {
				return
			}
			c.s.handleWsMessage(t, o)
		})
	}
	c.mu.Lock()
	c.open = false
	c.mu.Unlock()
	conn.CloseNow()
	<-done
}
