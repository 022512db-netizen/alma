package teamhost

// G283 (PLAN.md): hosting a team while the lazy Node child is idle.
//
// The listener used to start only when Node's TeamCore.startHost ran (the
// team-host op start), so a desktop with hosting on kept Node up for good.
// Now Go binds the listener on its own (StartIdle) with no backend: every
// request and op Go answers natively stays in Go, and anything else (a
// proxied route, an op only Node answers) wakes the child and waits for
// it. When Node's startHost then sends start for the same port, the idle
// listener is adopted (its gen and member sockets stay, and Node hears who
// is connected). A parked child's stop detaches the backend again instead
// of closing the members' sockets.
//
// While idle Go stands in for the ops the listener asks of Node:
//   - presence / members-changed: TeamCore.membersChanged, fanned out here;
//   - busy: threadBusy(id, 'team') from Go's generations (cfg.Busy);
//   - submit-added: the index and message_added of a member's post
//     (cfg.Added), whose fan-out reaches the sockets before the answer;
//   - relay-status: nothing to tell (the next Node reads the relay op).
//
// and ThreadEvent stands in for TeamCore.onThreadEvent: Go's thread
// broadcasts reach the members of a team channel.

import (
	"context"
	"database/sql"
	"log"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// adoptWait is how long a request that needs Node waits for one.
var adoptWait = 60 * time.Second

func (l *listener) backendAddr() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.backend
}

// adopt hands the listener to Node's listener app at backend; false when
// it was stopped.
func (l *listener) adopt(backend string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.stopped {
		return false
	}
	if l.backend == "" {
		close(l.adopted)
	}
	l.backend = backend
	return true
}

// detach drops the backend (its Node went away; the sockets stay).
func (l *listener) detach() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.backend != "" {
		l.backend = ""
		l.adopted = make(chan struct{})
	}
}

// awaitBackend wakes Node when the listener has none and waits for its
// listener app to adopt this one; false when it did not in time (or the
// listener stopped, or ctx ended).
func (l *listener) awaitBackend(ctx context.Context, reason string) bool {
	l.mu.Lock()
	backend, adopted, stopped := l.backend, l.adopted, l.stopped
	l.mu.Unlock()
	if backend != "" {
		return true
	}
	if stopped {
		return false
	}
	wake := l.rt.cfg.Wake
	if wake == nil {
		return false
	}
	wake(reason)
	t := time.NewTimer(adoptWait)
	defer t.Stop()
	select {
	case <-adopted:
		return l.backendAddr() != ""
	case <-l.done:
	case <-ctx.Done():
	case <-t.C:
		log.Printf("[team-host] Node did not take over the listener in %s (%s)", adoptWait, reason)
	}
	return false
}

// StartIdle binds the listener on port with no Node behind it; a listener
// already on port (idle or adopted) is kept.
func (rt *Runtime) StartIdle(port int) error {
	if l := rt.listener(); l != nil && l.port == port {
		return nil
	}
	if err := rt.Start(port, ""); err != nil {
		return err
	}
	log.Printf("[team-host] hosting on port %d in Go while Node is idle", port)
	return nil
}

// Detach keeps the listener and its member sockets when Node goes away.
func (rt *Runtime) Detach() {
	if l := rt.listener(); l != nil {
		l.detach()
		log.Printf("[team-host] Node parked; the listener on port %d stays in Go", l.port)
	}
}

// IdleHost is the idle listener's port and the member ids connected to it
// (TeamCore.hostStatus while Go hosts); ok false when Node hosts or no
// listener runs.
func (rt *Runtime) IdleHost() (port int, connected []string, ok bool) {
	l := rt.listener()
	if l == nil || l.backendAddr() != "" {
		return 0, nil, false
	}
	return l.port, l.memberIDs(), true
}

// Idle reports a listener with no Node behind it.
func (rt *Runtime) Idle() bool {
	l := rt.listener()
	return l != nil && l.backendAddr() == ""
}

// callIdle answers op body in Go while the listener has no backend;
// errDefer: Node must.
func (rt *Runtime) callIdle(ctx context.Context, l *listener, body *jsonx.Object) (*jsonx.Object, error) {
	op, _ := body.Val("op").(string)
	out := jsonx.NewObject()
	switch op {
	case "presence", "members-changed":
		if !rt.goReads() {
			return nil, errDefer
		}
		view, err := rt.membersView(ctx, l.memberIDs())
		if err != nil {
			return nil, errDefer
		}
		rt.fanOut(ctx, l, "team_members_changed", view)
		if op == "presence" {
			name, err := rt.teamName(ctx)
			if err != nil {
				return nil, errDefer
			}
			out.Set("teamName", name)
			return out, nil
		}
		out.Set("ok", true)
		return out, nil
	case "busy":
		ids, ok := body.Val("ids").([]any)
		if !ok || rt.cfg.Busy == nil {
			return nil, errDefer
		}
		list := make([]any, len(ids))
		for i, v := range ids {
			id, _ := v.(string)
			list[i] = rt.cfg.Busy(id)
		}
		out.Set("busy", list)
		return out, nil
	case "submit-added":
		tid, _ := body.Val("threadId").(string)
		mid, _ := body.Val("messageId").(string)
		userPart, _ := body.Val("userPart").(bool)
		if rt.cfg.Added == nil || !rt.cfg.Added(ctx, tid, mid, userPart) {
			return nil, errDefer
		}
		rt.flushEvents(ctx)
		out.Set("ok", true)
		return out, nil
	case "relay-status":
		out.Set("ok", true)
		return out, nil
	}
	return nil, errDefer
}

// fanOut is TeamCore.fanOut: one frame to every member socket, a revoked
// member's closed, and to the organizer's own sockets (Local).
func (rt *Runtime) fanOut(ctx context.Context, l *listener, typ string, data any) {
	raw := jsonx.NewObject()
	raw.Set("type", typ)
	raw.Set("data", data)
	raw.Set("timestamp", nowISO())
	raw.Set("team", true)
	frame := jsonx.Marshal(raw)
	l.broadcast(frame, rt.revokeList(ctx, l))
	if rt.cfg.Local != nil {
		rt.cfg.Local(frame) // deps.emitLocal(raw)
	}
}

// revokeList is GoTeamLink.broadcast's isRevoked over the connected ids:
// a member who is no longer active.
func (rt *Runtime) revokeList(ctx context.Context, l *listener) map[string]bool {
	ids := l.memberIDs()
	if len(ids) == 0 || rt.cfg.DB == nil {
		return nil
	}
	db := rt.cfg.DB()
	if db == nil {
		return nil
	}
	rows, err := db.QueryContext(ctx, `SELECT id, status FROM team_members`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	active := map[string]bool{}
	for rows.Next() {
		var id, status string
		if rows.Scan(&id, &status) == nil && status == "active" {
			active[id] = true
		}
	}
	var out map[string]bool
	for _, id := range ids {
		if !active[id] {
			if out == nil {
				out = map[string]bool{}
			}
			out[id] = true
		}
	}
	return out
}

// ---- TeamCore.onThreadEvent --------------------------------------------------

// eventQueue runs thread events in order on one goroutine.
type eventQueue struct {
	mu      sync.Mutex
	items   []eventItem
	running bool
}

type eventItem struct {
	frame []byte
	done  chan struct{}
}

func (rt *Runtime) enqueue(it eventItem) {
	q := &rt.events
	q.mu.Lock()
	q.items = append(q.items, it)
	if q.running {
		q.mu.Unlock()
		return
	}
	q.running = true
	q.mu.Unlock()
	go func() {
		for {
			q.mu.Lock()
			if len(q.items) == 0 {
				q.running = false
				q.mu.Unlock()
				return
			}
			next := q.items[0]
			q.items = q.items[1:]
			q.mu.Unlock()
			if next.done != nil {
				close(next.done)
				continue
			}
			rt.threadEvent(next.frame)
		}
	}()
}

// flushEvents waits until the events queued before it went out.
func (rt *Runtime) flushEvents(ctx context.Context) {
	done := make(chan struct{})
	rt.enqueue(eventItem{done: done})
	t := time.NewTimer(5 * time.Second)
	defer t.Stop()
	select {
	case <-done:
	case <-ctx.Done():
	case <-t.C:
	}
}

// ThreadEvent is a thread broadcast frame ({type, data, timestamp}); while
// the listener is idle it reaches the members of a team channel (Node's
// onThreadEvent does when it hosts).
func (rt *Runtime) ThreadEvent(frame []byte) {
	if rt == nil || !rt.Idle() || len(frame) == 0 {
		return
	}
	if rt.cfg.NodeIdle != nil && !rt.cfg.NodeIdle() {
		return // a waking Node fans its own events out once it adopts
	}
	rt.enqueue(eventItem{frame: append([]byte(nil), frame...)})
}

var forwardedEvents = map[string]bool{
	"message_added": true, "message_updated": true, "message_deleted": true,
	"thread_generating": true, "thread_updated": true, "generation_error": true,
}

func (rt *Runtime) threadEvent(frame []byte) {
	l := rt.listener()
	if l == nil || l.backendAddr() != "" || !rt.goReads() {
		return
	}
	v, err := jsonx.Parse(frame)
	if err != nil {
		return
	}
	ev, ok := jsonx.AsObject(v)
	if !ok {
		return
	}
	typ, _ := ev.Val("type").(string)
	d, _ := jsonx.AsObject(ev.Val("data"))
	if d == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	db, err := rt.db()
	if err != nil {
		return
	}
	if typ == "thread_deleted" {
		id, _ := d.Val("id").(string)
		kind, ok := channelKind(ctx, db, id)
		if !ok {
			return
		}
		// Node's own onThreadEvent unregisters it once awake; while it is
		// idle the row goes here.
		if rt.cfg.NodeIdle != nil && rt.cfg.NodeIdle() {
			unregisterChannel(ctx, db, id, kind)
		}
		chans, err := rt.channelsView(ctx)
		if err != nil {
			return
		}
		o := jsonx.NewObject()
		o.Set("channels", chans)
		rt.fanOut(ctx, l, "team_channels_changed", o)
		return
	}
	if !forwardedEvents[typ] {
		return
	}
	tid, has := d.Val("threadId").(string)
	if !has && (typ == "thread_generating" || typ == "thread_updated") {
		tid, _ = d.Val("id").(string)
	}
	kind, ok := channelKind(ctx, db, tid)
	if !ok {
		return
	}
	payload := any(d)
	if typ == "message_added" || typ == "message_updated" {
		// toView(data): the event's data is the (enriched) message row.
		if _, has := d.Get("message"); has {
			vw, err := rt.newViewer(ctx)
			if err != nil {
				return
			}
			vw.event = true
			view, err := vw.view(d)
			if err != nil {
				log.Printf("[team-host] %s of %s: no team view (%v)", typ, tid, err)
				return
			}
			payload = view
		}
	}
	rt.fanOut(ctx, l, typ, payload)
	if typ == "thread_updated" && kind == "thread" {
		chans, err := rt.channelsView(ctx)
		if err != nil {
			return
		}
		o := jsonx.NewObject()
		o.Set("channels", chans)
		rt.fanOut(ctx, l, "team_channels_changed", o)
	}
}

// channelKind is isTeamChannel with the channel's kind.
func channelKind(ctx context.Context, db *sql.DB, threadID string) (string, bool) {
	if threadID == "" {
		return "", false
	}
	var kind string
	if err := db.QueryRowContext(ctx, `SELECT kind FROM team_channels WHERE thread_id = ?`, threadID).Scan(&kind); err != nil {
		return "", false
	}
	return kind, true
}

// unregisterChannel is service.ts unregisterChannel (its audit row too).
func unregisterChannel(ctx context.Context, db *sql.DB, threadID, kind string) {
	if _, err := db.ExecContext(ctx, `DELETE FROM team_channels WHERE thread_id = ?`, threadID); err != nil {
		log.Printf("[team-host] unregister %s: %v", threadID, err)
		return
	}
	action := "channel.remove"
	if kind == "thread" {
		action = "thread.unshare"
	}
	detail := jsonx.NewObject()
	detail.Set("threadId", threadID)
	audit(ctx, db, "organizer", action, detail)
}
