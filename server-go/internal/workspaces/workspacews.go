package workspaces

import (
	"context"
	"crypto/sha256"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/yetone/alma/server-go/internal/fswatch"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/wshub"
)

// G9b: /ws/workspace/:id, the file explorer's live tree (server.ts's
// "Workspace file watching WebSocket"). On connect: the tree; then, for
// each change the workspace's watcher (internal/fswatch, Node's
// WorkspaceFileWatcher) reports, a file_change frame and, 1s after the
// last one, the tree again. set_show_hidden_files rebuilds it at once.
// An unknown id gets {type:'error'} and a close without a status (1005).
//
// A remote-host workspace's tree is its daemon's tree call (G381, as
// Node: no watcher, the client refreshes on demand). Node keeps whatever
// Go cannot look up (no database yet), and a remote workspace when Go has
// no daemons, no path or ALMA_NODE_REMOTE_TREE=1.
// ALMA_NODE_GEN_WORKSPACE_WS=1, or ALMA_NODE_GEN_OWNER=1, leaves the
// socket to Node.

// WorkspaceWSPrefix is the socket's path prefix.
const WorkspaceWSPrefix = "/ws/workspace/"

// workspaceTreeDebounce is the per-connection wait before the tree is
// rebuilt after a change.
const workspaceTreeDebounce = 1000 * time.Millisecond

// WorkspaceWSEnabled reports whether Go serves /ws/workspace/:id.
func WorkspaceWSEnabled() bool {
	return os.Getenv("ALMA_NODE_GEN_WORKSPACE_WS") != "1" && os.Getenv("ALMA_NODE_GEN_OWNER") != "1"
}

// Watcher is the process's workspace watcher.
var Watcher = fswatch.Default

func workspaceWSID(r *http.Request) string {
	return strings.Replace(r.URL.EscapedPath(), WorkspaceWSPrefix, "", 1)
}

// WorkspaceSocket serves /ws/workspace/:id; fallback gets what Node keeps.
func (s *Service) WorkspaceSocket(fallback http.Handler) http.Handler {
	ch := &wshub.Channel{Name: "workspace", Admit: s.AdmitWS, ManualJoin: true}
	var mu sync.Mutex
	conns := map[*wshub.Client]*workspaceConn{}
	ch.OnClientOpen = func(c *wshub.Client) error {
		wc, _ := c.Request.Context().Value(workspaceCtxKey{}).(*workspaceConn)
		if wc == nil {
			c.Send(errFrame)
			c.CloseAfterQueued(websocket.StatusNoStatusRcvd, "")
			return nil
		}
		wc.client = c
		mu.Lock()
		conns[c] = wc
		mu.Unlock()
		log.Printf("Workspace watcher client connected for %s", wc.id)
		wc.start()
		return nil
	}
	ch.OnClientMessage = func(c *wshub.Client, msg []byte) {
		mu.Lock()
		wc := conns[c]
		mu.Unlock()
		if wc != nil {
			wc.message(msg)
		}
	}
	ch.OnClientClose = func(c *wshub.Client) {
		mu.Lock()
		wc := conns[c]
		delete(conns, c)
		mu.Unlock()
		if wc != nil {
			wc.close()
			log.Printf("Workspace watcher client disconnected for %s", wc.id)
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		db := s.db()
		if db == nil {
			fallback.ServeHTTP(w, r)
			return
		}
		id := workspaceWSID(r)
		ws, err := byID(r.Context(), db, id)
		if err != nil || ws != nil && ws.RemoteHostID() != "" && (s.RemoteTree == nil || ws.Path() == "" || os.Getenv("ALMA_NODE_REMOTE_TREE") == "1") {
			fallback.ServeHTTP(w, r)
			return
		}
		if ws != nil {
			stopCtx, stopCancel := context.WithCancel(context.Background())
			wc := &workspaceConn{id: id, path: ws.Path(), wake: make(chan struct{}, 1), stop: make(chan struct{}), stopCtx: stopCtx, stopCancel: stopCancel}
			if host := ws.RemoteHostID(); host != "" {
				ctx, cancel := context.WithCancel(context.Background())
				wc.cancel = cancel
				p := ws.Path()
				wc.remote = func(hidden bool) (any, error) { return s.RemoteTree(ctx, host, p, hidden) }
			}
			r = r.WithContext(context.WithValue(r.Context(), workspaceCtxKey{}, wc))
		}
		ch.ServeHTTP(w, r)
	})
}

type workspaceCtxKey struct{}

var errFrame = []byte(jsonx.MarshalString(obj("type", "error", "error", "Workspace not found")))

// workspaceConn is one connection's state: the hidden-files flag, the
// debounce timer and the trees waiting to be built, built one at a time
// in the order asked for.
type workspaceConn struct {
	id, path string
	client   *wshub.Client
	sub      *fswatch.Sub
	// remote builds a remote workspace's tree (G381); cancel ends its call.
	remote func(hidden bool) (any, error)
	cancel context.CancelFunc

	mu           sync.Mutex
	hidden       bool
	timer        *time.Timer
	queue        []bool // each asked-for tree's showHiddenFiles
	hasTreeHash  bool
	lastTreeHash [32]byte
	closed       bool
	wake         chan struct{}
	stop         chan struct{}
	stopCtx      context.Context
	stopCancel   context.CancelFunc
	stopped      sync.WaitGroup
}

func (wc *workspaceConn) start() {
	wc.stopped.Add(1)
	go wc.builder()
	wc.sendTree()
	if wc.remote == nil {
		wc.sub = Watcher.Start(wc.id, wc.path, wc.onChange)
	}
}

// sendTree is sendFileTree: the flag is read when it is asked for.
func (wc *workspaceConn) sendTree() {
	wc.mu.Lock()
	if !wc.closed {
		wc.queue = append(wc.queue, wc.hidden)
	}
	wc.mu.Unlock()
	select {
	case wc.wake <- struct{}{}:
	default:
	}
}

func (wc *workspaceConn) builder() {
	defer wc.stopped.Done()
	for {
		select {
		case <-wc.stop:
			return
		case <-wc.wake:
		}
		for {
			wc.mu.Lock()
			if wc.closed || len(wc.queue) == 0 {
				wc.mu.Unlock()
				break
			}
			hidden := wc.queue[0]
			wc.queue = wc.queue[1:]
			wc.mu.Unlock()
			var files any
			if wc.remote != nil {
				var err error
				if files, err = wc.remote(hidden); err != nil {
					log.Printf("[Workspace WS] Failed to build file tree: %v", err)
					continue
				}
			} else {
				res, err := buildTreeCached(wc.stopCtx, wc.path, hidden, treeMaxEntries, -1, false)
				if err != nil {
					if wc.stopCtx == nil || wc.stopCtx.Err() == nil {
						log.Printf("[Workspace WS] Failed to build file tree: %s cannot be read", wc.path)
					}
					continue
				}
				files = res.nodes
			}
			payload := []byte(jsonx.MarshalString(obj("type", "file_tree_sync", "files", files)))
			if os.Getenv("ALMA_NO_WS_TREE_DEDUP") != "1" {
				sum := sha256.Sum256(payload)
				if wc.hasTreeHash && wc.lastTreeHash == sum {
					continue
				}
				wc.lastTreeHash = sum
				wc.hasTreeHash = true
			}
			wc.client.Send(payload)
		}
	}
}

func (wc *workspaceConn) onChange(ev fswatch.Event) {
	wc.mu.Lock()
	if wc.closed {
		wc.mu.Unlock()
		return
	}
	wc.client.Send([]byte(jsonx.MarshalString(obj("type", "file_change", "eventType", ev.Type, "path", ev.Path, "timestamp", ev.Timestamp))))
	if wc.timer != nil {
		wc.timer.Stop()
	}
	wc.timer = time.AfterFunc(workspaceTreeDebounce, wc.sendTree)
	wc.mu.Unlock()
}

// message is the socket's 'message' handler: JSON.parse, and only
// set_show_hidden_files is acted on (showHiddenFiles === true).
func (wc *workspaceConn) message(msg []byte) {
	v, err := jsonx.Parse(msg)
	if err != nil {
		log.Printf("[Workspace WS] Failed to parse message: %v", err)
		return
	}
	o, ok := jsonx.AsObject(v)
	if !ok {
		return
	}
	if t, _ := o.Val("type").(string); t != "set_show_hidden_files" {
		return
	}
	hidden, _ := o.Val("showHiddenFiles").(bool)
	wc.mu.Lock()
	wc.hidden = hidden
	wc.mu.Unlock()
	log.Printf("[Workspace WS] showHiddenFiles set to %v for %s", hidden, wc.id)
	wc.sendTree()
}

func (wc *workspaceConn) close() {
	wc.mu.Lock()
	wc.closed = true
	if wc.timer != nil {
		wc.timer.Stop()
	}
	wc.queue = nil
	wc.mu.Unlock()
	if wc.sub != nil {
		Watcher.Remove(wc.id, wc.sub)
	}
	if wc.cancel != nil {
		wc.cancel()
	}
	if wc.stopCancel != nil {
		wc.stopCancel()
	}
	close(wc.stop)
	wc.stopped.Wait()
}
