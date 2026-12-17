package computeruse

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"
)

// Lanes is computerUseManager's shared connection and its lanes (callLane)
// for a client that asks the daemon itself: the screen session. Each lane
// is a connection of its own to the same daemon, so the phone's pointer
// and scroll ("input"), its scrollbar reads ("aside"), the lock poll
// ("session") and unlock ("unlock") never queue behind a capture or an AX
// walk on the shared one ("") nor behind each other. A lane that can't
// open falls back to the shared connection.
type Lanes struct {
	// Ensure makes sure a daemon runs (vetted, or spawned) and says where
	// its socket is; stale: the last socket did not answer.
	Ensure func(ctx context.Context, stale bool) (string, error)
	// Dial opens a connection (nil: the unix socket, connectTimeout).
	Dial func(path string) (net.Conn, error)
	// GOOS is runtime.GOOS unless a test sets it.
	GOOS string

	mu    sync.Mutex
	sock  string
	conns map[string]*conn
	done  bool
}

// Error is a computer-use error: the daemon's {code, message, hint}, or
// the connection's own (timeout, connection_reset, helper_disconnected,
// aborted, helper_unreachable).
type Error struct {
	Code, Message, Hint string
}

func (e *Error) Error() string { return e.Message }

// Retryable is isRetryableComputerUseError: the same request may simply
// be sent again.
func (e *Error) Retryable() bool {
	switch e.Code {
	case "timeout", "connection_reset", "helper_disconnected":
		return true
	}
	return false
}

func laneError(e *cuError) *Error {
	out := &Error{Message: e.Message}
	if s, ok := e.Code.(string); ok && e.HasCode {
		out.Code = s
	}
	if s, ok := e.Hint.(string); ok && e.HasHint {
		out.Hint = s
	}
	return out
}

func (l *Lanes) goos() string {
	if l.GOOS != "" {
		return l.GOOS
	}
	return (&Driver{}).goos()
}

func (l *Lanes) dial(path string) (net.Conn, error) {
	if l.Dial != nil {
		return l.Dial(path)
	}
	return net.DialTimeout("unix", path, connectTimeout)
}

// Call sends cmd on lane and returns the reply's data. Errors are *Error.
func (l *Lanes) Call(ctx context.Context, lane, cmd string, args any, timeout time.Duration) (any, error) {
	if l.goos() != "darwin" {
		return nil, &Error{Code: "unsupported_platform", Message: UnsupportedPlatformMessage}
	}
	c, err := l.conn(ctx, lane)
	if err != nil {
		return nil, err
	}
	res := c.requestCtx(ctx.Done(), cmd, args, timeout)
	if res.err != nil {
		return nil, laneError(res.err)
	}
	return res.data, nil
}

// conn is the lane's connection, opened (and the daemon made sure of) when
// it has none; a lane that can't open is the shared one.
func (l *Lanes) conn(ctx context.Context, lane string) (*conn, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.done {
		return nil, &Error{Code: "helper_stopped", Message: "Alma is quitting."}
	}
	if l.conns == nil {
		l.conns = map[string]*conn{}
	}
	shared, err := l.openLocked(ctx, "")
	if err != nil {
		return nil, err
	}
	if lane == "" {
		return shared, nil
	}
	if c := l.conns[lane]; c != nil && c.usable() {
		return c, nil
	}
	nc, err := l.dial(l.sock)
	if err != nil {
		// If the daemon restarted on a new socket while the idle shared
		// connection hadn't noticed EOF yet, re-ensure before falling back.
		if sock, e := l.ensure(ctx, true); e == nil && sock != "" && sock != l.sock {
			l.closeAllLocked()
			l.sock = sock
			if snc, se := l.dial(sock); se == nil {
				sc := newConn(snc)
				l.conns[""] = sc
				if lnc, le := l.dial(sock); le == nil {
					lc := newConn(lnc)
					l.conns[lane] = lc
					return lc, nil
				}
				return sc, nil
			}
		}
		return shared, nil
	}
	c := newConn(nc)
	l.conns[lane] = c
	return c, nil
}

func (l *Lanes) openLocked(ctx context.Context, lane string) (*conn, error) {
	if c := l.conns[lane]; c != nil && c.usable() {
		return c, nil
	}
	var last error
	for _, stale := range []bool{false, true} {
		sock, err := l.ensure(ctx, stale)
		if err != nil {
			return nil, err
		}
		if sock != l.sock {
			l.closeAllLocked()
			l.sock = sock
		}
		nc, err := l.dial(sock)
		if err == nil {
			c := newConn(nc)
			l.conns[lane] = c
			return c, nil
		}
		last = err
	}
	return nil, &Error{Code: "helper_unreachable", Message: fmt.Sprintf("Failed to connect to computer-use daemon at %s: %s", l.sock, dialError(last))}
}

func (l *Lanes) ensure(ctx context.Context, stale bool) (string, error) {
	if l.Ensure == nil {
		return "", &Error{Code: "helper_missing", Message: "Alma Computer Use helper not found. Run `pnpm build:computer-use` or reinstall Alma."}
	}
	sock, err := l.Ensure(ctx, stale)
	if err == nil {
		return sock, nil
	}
	var e *Error
	if errors.As(err, &e) {
		return "", e
	}
	return "", &Error{Code: "helper_unreachable", Message: err.Error()}
}

func (l *Lanes) closeAllLocked() {
	for k, c := range l.conns {
		delete(l.conns, k)
		go c.close(newCUError("helper_disconnected", "computer-use daemon disconnected."))
	}
}

// Close drops every connection; later calls hear helper_stopped.
func (l *Lanes) Close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.done = true
	if l.conns != nil {
		l.closeAllLocked()
	}
}
