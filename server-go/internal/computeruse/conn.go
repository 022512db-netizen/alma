package computeruse

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// cuError is a ComputerUseError: Code and Hint are the payload's raw values
// (nil and absent are told apart by HasCode and HasHint).
type cuError struct {
	Message string
	Code    any
	HasCode bool
	Hint    any
	HasHint bool
	// Internal is a throw that is no ComputerUseError (cuSend's 500
	// {error: message || 'computer-use failed', code: 'internal'}).
	Internal bool
}

func newCUError(code, message string) *cuError {
	return &cuError{Message: message, Code: code, HasCode: true}
}

// payloadError is new ComputerUseError(payload) for a daemon's error value.
func payloadError(v any, present bool) *cuError {
	if !present || v == nil {
		return newCUError("internal", "unknown error")
	}
	o, _ := jsonx.AsObject(v)
	e := &cuError{}
	if o == nil {
		return e // a primitive or array: no message, code or hint
	}
	// super(payload.message): Error(undefined) has message ''.
	if m, ok := o.Get("message"); ok {
		e.Message = jsonx.ToString(m)
	}
	e.Code, e.HasCode = o.Get("code")
	e.Hint, e.HasHint = o.Get("hint")
	return e
}

func (e *cuError) codeIs(s string) bool {
	c, ok := e.Code.(string)
	return e.HasCode && ok && c == s
}

// result is one settled request: data (has=false for an absent data
// field, which res.json sends as an empty body) or an error.
type result struct {
	data any
	has  bool
	err  *cuError
}

type waiter struct {
	cmd     string
	timeout time.Duration
	ch      chan result
}

type sentReq struct {
	id      string
	cmd     string
	timeout time.Duration
}

// conn is computerUseConnection.ts's DaemonConnection: the daemon answers a
// connection's requests one at a time in order. A request that runs out of
// time is cancelled alone; the connection is reset only when the request at
// the head of the queue outlives its own timeout.
type conn struct {
	nc        net.Conn
	mu        sync.Mutex
	waiters   map[string]*waiter
	sent      []sentReq
	headTimer *time.Timer
	closed    *cuError
	done      chan struct{}
}

func newConn(nc net.Conn) *conn {
	c := &conn{nc: nc, waiters: map[string]*waiter{}, done: make(chan struct{})}
	go c.read()
	return c
}

func (c *conn) usable() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closed == nil
}

func newID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func (c *conn) request(cmd string, args any, timeout time.Duration) result {
	return c.requestCtx(nil, cmd, args, timeout)
}

// requestCtx is request with the caller's signal: a cancelled ctx settles
// this request alone with "aborted" (nil: none).
func (c *conn) requestCtx(done <-chan struct{}, cmd string, args any, timeout time.Duration) result {
	c.mu.Lock()
	if c.closed != nil {
		e := *c.closed
		c.mu.Unlock()
		return result{err: &e}
	}
	select {
	case <-done:
		c.mu.Unlock()
		return result{err: aborted(cmd)}
	default:
	}
	id := newID()
	w := &waiter{cmd: cmd, timeout: timeout, ch: make(chan result, 1)}
	c.waiters[id] = w
	c.sent = append(c.sent, sentReq{id: id, cmd: cmd, timeout: timeout})
	if len(c.sent) == 1 {
		c.armHeadLocked()
	}
	line := jsonx.NewObject()
	line.Set("id", id)
	line.Set("cmd", cmd)
	line.Set("args", args)
	buf := append(jsonx.Marshal(line), '\n')
	_ = c.nc.SetWriteDeadline(time.Now().Add(timeout))
	_, err := c.nc.Write(buf)
	if err != nil {
		c.forgetLocked(id)
		delete(c.waiters, id)
		c.mu.Unlock()
		return result{err: &cuError{Message: err.Error(), Internal: true}}
	}
	c.mu.Unlock()

	t := time.NewTimer(timeout)
	defer t.Stop()
	select {
	case r := <-w.ch:
		return r
	case <-t.C:
		return c.drop(id, w, newCUError("timeout", fmt.Sprintf("computer-use %s timed out after %dms", cmd, timeout.Milliseconds())))
	case <-done:
		return c.drop(id, w, aborted(cmd))
	}
}

// drop settles a request on the caller's side; the daemon's late answer
// finds no waiter.
func (c *conn) drop(id string, w *waiter, e *cuError) result {
	c.mu.Lock()
	if c.waiters[id] == w {
		delete(c.waiters, id)
		c.mu.Unlock()
		return result{err: e}
	}
	c.mu.Unlock()
	return <-w.ch // settled meanwhile
}

func aborted(cmd string) *cuError {
	return newCUError("aborted", fmt.Sprintf("computer-use %s was cancelled", cmd))
}

func (c *conn) armHeadLocked() {
	if c.headTimer != nil {
		c.headTimer.Stop()
		c.headTimer = nil
	}
	if len(c.sent) == 0 || c.closed != nil {
		return
	}
	head := c.sent[0]
	c.headTimer = time.AfterFunc(head.timeout, func() {
		c.mu.Lock()
		if len(c.sent) == 0 || c.sent[0].id != head.id || c.closed != nil {
			c.mu.Unlock()
			return
		}
		c.mu.Unlock()
		c.close(newCUError("connection_reset", fmt.Sprintf("computer-use connection was reset: the helper did not finish %s within %dms", head.cmd, head.timeout.Milliseconds())))
	})
}

func (c *conn) forgetLocked(id string) {
	for i, s := range c.sent {
		if s.id == id {
			c.sent = append(c.sent[:i], c.sent[i+1:]...)
			if i == 0 {
				c.armHeadLocked()
			}
			return
		}
	}
}

// close rejects every waiting request with reason; on a reset, the head
// request (the one the daemon is stuck on) hears a timeout. Its own timer,
// set before the watchdog, has always fired by then in Node, so it hears
// that timer's message.
func (c *conn) close(reason *cuError) {
	c.mu.Lock()
	if c.closed != nil {
		c.mu.Unlock()
		return
	}
	c.closed = reason
	if c.headTimer != nil {
		c.headTimer.Stop()
		c.headTimer = nil
	}
	head := ""
	if len(c.sent) > 0 {
		head = c.sent[0].id
	}
	for id, w := range c.waiters {
		e := reason
		if reason.codeIs("connection_reset") && id == head {
			e = newCUError("timeout", fmt.Sprintf("computer-use %s timed out after %dms", w.cmd, w.timeout.Milliseconds()))
		}
		w.ch <- result{err: e}
	}
	c.waiters = map[string]*waiter{}
	c.sent = nil
	c.mu.Unlock()
	_ = c.nc.Close()
}

func (c *conn) read() {
	defer close(c.done)
	r := bufio.NewReader(c.nc)
	for {
		line, err := r.ReadBytes('\n')
		if err != nil {
			break
		}
		line = line[:len(line)-1]
		if len(line) > 0 {
			c.handle(line)
		}
	}
	c.close(newCUError("helper_disconnected", "computer-use daemon disconnected."))
}

func (c *conn) handle(line []byte) {
	text := strings.ToValidUTF8(string(line), "�")
	v, err := jsonx.Parse([]byte(text))
	if err != nil {
		return
	}
	o, _ := jsonx.AsObject(v)
	if o == nil {
		return
	}
	// Server-push events carry "evt":true and no id correlation.
	if bytes.Contains(line, []byte(`"evt":true`)) && o.Val("evt") == true {
		return
	}
	id, ok := o.Val("id").(string)
	if !ok {
		return
	}
	c.mu.Lock()
	c.forgetLocked(id)
	w := c.waiters[id]
	if w == nil {
		c.mu.Unlock()
		return // timed out earlier: the late answer is dropped
	}
	delete(c.waiters, id)
	c.mu.Unlock()
	if jsonx.Truthy(o.Val("ok")) {
		d, has := o.Get("data")
		w.ch <- result{data: d, has: has}
		return
	}
	w.ch <- result{err: payloadError(o.Get("error"))}
}
