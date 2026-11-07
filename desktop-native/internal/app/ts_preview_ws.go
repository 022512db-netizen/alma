package app

// The preview server's status socket, /ws/preview/:workspaceId, as the
// TSX's startPreview opens it (ArtifactWorkspaceContext.tsx): it is
// dialled before the start request (waiting up to 5s for it to open) and
// every preview_status frame replaces the preview state, so a failed
// start shows the server's error ("Could not detect project type...")
// rather than the status endpoint's "stopped".

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/yetone/alma/desktop-native/internal/api"
)

type tsPreviewState struct {
	ws     string
	seq    int
	cancel context.CancelFunc
	ready  chan struct{}
	frames int // preview_status frames applied (tests)
}

var (
	tsPreviewStatesMu sync.Mutex
	tsPreviewStates   = map[*App]*tsPreviewState{}
)

func (a *App) tsPreviewS() *tsPreviewState {
	tsPreviewStatesMu.Lock()
	defer tsPreviewStatesMu.Unlock()
	s := tsPreviewStates[a]
	if s == nil {
		s = &tsPreviewState{}
		tsPreviewStates[a] = s
	}
	return s
}

// tsPreviewWatch keeps the socket of s's bound workspace open (UI thread)
// and returns a channel closed once it has opened. A socket of an earlier
// binding is closed; the socket closes itself once the binding changes.
func (a *App) tsPreviewWatch(s *artState) <-chan struct{} {
	ps := a.tsPreviewS()
	ws, seq := s.wsID, s.brw.seq
	if ps.cancel != nil && ps.ws == ws && ps.seq == seq {
		return ps.ready
	}
	if ps.cancel != nil {
		ps.cancel()
	}
	ctx, cancel := context.WithCancel(a.ctx)
	ready := make(chan struct{})
	ps.ws, ps.seq, ps.cancel, ps.ready = ws, seq, cancel, ready
	u := a.client.WSURL("/ws/preview/" + url.PathEscape(ws))
	go a.tsPreviewLoop(ctx, cancel, s, seq, u, ready)
	return ready
}

// tsPreviewLoop redials until the binding changes (checked on every frame
// and every few seconds).
func (a *App) tsPreviewLoop(ctx context.Context, cancel context.CancelFunc, s *artState, seq int, u string, ready chan struct{}) {
	defer cancel()
	var once sync.Once
	go func() {
		t := time.NewTicker(2 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				a.update(func() {
					if s.brw.seq != seq {
						cancel()
					}
				})
			}
		}
	}()
	backoff := time.Second
	for ctx.Err() == nil {
		dctx, dcancel := context.WithTimeout(ctx, 10*time.Second)
		conn, _, err := websocket.Dial(dctx, u, nil)
		dcancel()
		if err == nil {
			once.Do(func() { close(ready) })
			backoff = time.Second
			conn.SetReadLimit(4 << 20)
			a.tsPreviewConn(ctx, cancel, s, seq, conn)
			conn.CloseNow()
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, 15*time.Second)
	}
}

func (a *App) tsPreviewConn(ctx context.Context, cancel context.CancelFunc, s *artState, seq int, conn *websocket.Conn) {
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			return
		}
		var m struct {
			Type string `json:"type"`
			api.ArtPreviewInfo
		}
		if json.Unmarshal(data, &m) != nil || m.Type != "preview_status" {
			continue
		}
		info := m.ArtPreviewInfo
		a.update(func() {
			if s.brw.seq != seq {
				cancel()
				return
			}
			s.preview = &info
			a.tsPreviewS().frames++
			a.artBrowserFollow(s)
		})
	}
}

// tsPreviewWait waits (off the UI thread) for the socket to open, at most
// 5s, as startPreview does before its request.
func tsPreviewWait(ready <-chan struct{}) {
	select {
	case <-ready:
	case <-time.After(5 * time.Second):
	}
}

// tsPreviewErrMsg is the request's error as the TSX's request() throws it:
// the server's `error` string.
func tsPreviewErrMsg(err error) string {
	var ae *api.Error
	if errors.As(err, &ae) {
		if ae.Message == "" {
			return fmt.Sprintf("HTTP %d", ae.Status)
		}
		return ae.Message
	}
	return err.Error()
}

// tsPreviewStarting is startPreview's first step: the status turns to
// starting at once (keeping the last error and log), so Retry leaves the
// error page while the request runs.
func tsPreviewStarting(s *artState) {
	var cp api.ArtPreviewInfo
	if s.preview != nil {
		cp = *s.preview
	}
	cp.Status = "starting"
	s.preview = &cp
}

// tsPreviewTakes says whether a polled status may replace cur. The status
// endpoint forgets a failed start ("stopped"), and Electron never polls
// it: its error stays until the next start or stop.
func tsPreviewTakes(cur, polled *api.ArtPreviewInfo) bool {
	return polled != nil && !(cur != nil && cur.Status == "error" && polled.Status == "stopped")
}
