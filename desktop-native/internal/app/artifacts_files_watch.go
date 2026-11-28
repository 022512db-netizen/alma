package app

// The workspace file watcher: /ws/workspace/:id (server.ts's workspace
// socket), which sends the tree (file_tree_sync) and each change
// (file_change), and takes set_show_hidden_files.

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// artWatcher is one workspace's socket, kept open (and redialed) until
// artUnwatch.
type artWatcher struct {
	id     string
	cancel context.CancelFunc
	send   chan []byte
	hidden atomic.Bool // what a new connection asks for
}

// artWatch watches workspace id, replacing any other watch.
func (a *App) artWatch(id string) {
	a.artUnwatch()
	s := a.artS()
	c := s.cl(a)
	if c == nil || id == "" {
		return
	}
	ctx, cancel := context.WithCancel(artCtx(a))
	w := &artWatcher{id: id, cancel: cancel, send: make(chan []byte, 8)}
	s.watch = w
	w.hidden.Store(s.wsHidden)
	go a.artWatchLoop(ctx, s, w, c.ArtWorkspaceWSURL(id))
}

// artUnwatch closes the watch.
func (a *App) artUnwatch() {
	s := a.artS()
	if s.watch != nil {
		s.watch.cancel()
		s.watch = nil
	}
}

// artWatchSetHidden tells the server whether the tree it syncs holds
// hidden files.
func (a *App) artWatchSetHidden(s *artState, hidden bool) {
	if s.watch == nil {
		return
	}
	s.watch.hidden.Store(hidden)
	b, _ := json.Marshal(map[string]any{"type": "set_show_hidden_files", "showHiddenFiles": hidden})
	select {
	case s.watch.send <- b:
	default:
	}
}

type artWatchMsg struct {
	Type      string             `json:"type"`
	Files     []*api.ArtFileNode `json:"files"`
	EventType string             `json:"eventType"`
	Path      string             `json:"path"`
	Error     string             `json:"error"`
}

func (a *App) artWatchLoop(ctx context.Context, s *artState, w *artWatcher, u string) {
	backoff := time.Second
	for ctx.Err() == nil {
		dctx, dcancel := context.WithTimeout(ctx, 10*time.Second)
		conn, _, err := websocket.Dial(dctx, u, nil)
		dcancel()
		if err != nil {
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
			}
			backoff = min(backoff*2, 15*time.Second)
			continue
		}
		backoff = time.Second
		conn.SetReadLimit(64 << 20)
		a.artWatchConn(ctx, s, w, conn)
		conn.CloseNow()
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
	}
}

// artWatchConn serves one connection until it drops or the watch ends.
func (a *App) artWatchConn(ctx context.Context, s *artState, w *artWatcher, conn *websocket.Conn) {
	cctx, cancel := context.WithCancel(ctx)
	defer cancel()
	if w.hidden.Load() {
		b, _ := json.Marshal(map[string]any{"type": "set_show_hidden_files", "showHiddenFiles": true})
		_ = conn.Write(cctx, websocket.MessageText, b)
	}
	go func() {
		for {
			select {
			case <-cctx.Done():
				return
			case b := <-w.send:
				if err := conn.Write(cctx, websocket.MessageText, b); err != nil {
					cancel()
					return
				}
			}
		}
	}()
	for {
		_, data, err := conn.Read(cctx)
		if err != nil {
			return
		}
		var m artWatchMsg
		if json.Unmarshal(data, &m) != nil {
			continue
		}
		switch m.Type {
		case "file_tree_sync":
			files := m.Files
			a.update(func() {
				if s.watch != w || s.wsID != w.id {
					return
				}
				// A fetch in flight is older than this.
				s.files.treeSeq++
				s.files.loading = false
				a.artSetTree(s, files)
			})
		case "file_change":
			p, ev := m.Path, m.EventType
			a.update(func() {
				if s.watch != w || s.wsID != w.id {
					return
				}
				a.artFileChanged(p, ev)
			})
		}
	}
}
