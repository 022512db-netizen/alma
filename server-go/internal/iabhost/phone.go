package iabhost

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/coder/websocket"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// DecodeComponent is decodeURIComponent; ok=false where it throws.
func DecodeComponent(s string) (string, bool) {
	out, err := url.PathUnescape(s)
	if err != nil || !utf8.ValidString(out) {
		return "", false
	}
	return out, true
}

// threadWorkspace is the thread's workspace id (its artifact workspace
// when artifacts are on): "" for no thread or none; err when the lookup
// failed (Node's catch).
func threadWorkspace(ctx context.Context, db func() *sql.DB, threadID string) (string, error) {
	if db == nil || db() == nil {
		return "", errors.New("no database")
	}
	var enable sql.NullFloat64
	var artifactWS, ws sql.NullString
	err := db().QueryRowContext(ctx, `SELECT enable_artifacts, artifact_workspace_id, workspace_id FROM chat_threads WHERE id = ?`, threadID).
		Scan(&enable, &artifactWS, &ws)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if enable.Valid && enable.Float64 == 1 && artifactWS.String != "" {
		return artifactWS.String, nil
	}
	return ws.String, nil
}

// toHostLocked is toHost: dropped while no host is connected.
func (h *Hub) toHostLocked(o *jsonx.Object) {
	if h.connectedLocked() {
		h.host.send(jsonx.Marshal(o))
	}
}

// openLocked is open(sid, phone): live_open with the thread's workspace.
func (h *Hub) openLocked(ctx context.Context, sid string, p *phone) {
	if !h.connectedLocked() {
		return
	}
	ws, err := threadWorkspace(ctx, h.cfg.DB, p.threadID)
	if err != nil {
		ws = ""
	}
	o := jsonx.NewObject()
	o.Set("type", "live_open")
	o.Set("sid", sid)
	o.Set("threadId", p.threadID)
	o.Set("workspaceId", ws)
	h.toHostLocked(o)
}

func liveFrame(sid string, msg any) *jsonx.Object {
	o := jsonx.NewObject()
	o.Set("type", "live")
	o.Set("sid", sid)
	o.Set("msg", msg)
	return o
}

// ServePhone serves /ws/iab/<thread> while the host is connected:
// attachPhone, one sid per phone socket multiplexed over the host.
func (h *Hub) ServePhone(w http.ResponseWriter, r *http.Request, threadID string) {
	c, ok := h.accept(w, r, h.idle())
	if !ok {
		return
	}
	defer h.dropPhoneSock(c)
	h.mu.Lock()
	h.lseq++
	sid := "l" + strconv.Itoa(h.lseq)
	p := &phone{c: c, threadID: threadID}
	h.phones[sid] = p
	h.order = append(h.order, sid)
	h.openLocked(r.Context(), sid, p)
	h.mu.Unlock()

	for {
		_, data, err := c.conn.Read(context.Background())
		if err != nil {
			break
		}
		v, err := jsonx.Parse([]byte(jsonx.DecodeUTF8(data)))
		if err != nil {
			continue
		}
		var typ string
		switch m := v.(type) {
		case *jsonx.Object:
			typ = jsString(m.Val("type"), m.Has("type"))
		case []any:
			typ = "undefined"
		default:
			continue
		}
		if typ == "rtc_start" {
			o := v.(*jsonx.Object)
			relayOnly := o.Val("relayOnly") == true
			send := func(ice []any) {
				h.mu.Lock()
				defer h.mu.Unlock()
				if h.phones[sid] == nil {
					return
				}
				m := jsonx.NewObject()
				m.Set("type", "rtc_start")
				m.Set("relayOnly", relayOnly)
				m.Set("iceServers", ice)
				h.toHostLocked(liveFrame(sid, m))
			}
			// A cached answer settles before the phone's next message.
			if ice, ok := h.cachedIceServers(); ok {
				send(ice)
			} else {
				go func() { send(h.iceServers()) }()
			}
			continue
		}
		h.mu.Lock()
		h.toHostLocked(liveFrame(sid, v))
		h.mu.Unlock()
	}
	c.closeAfterQueued(websocket.StatusNormalClosure, "")
	h.mu.Lock()
	delete(h.phones, sid)
	for i, s := range h.order {
		if s == sid {
			h.order = append(h.order[:i:i], h.order[i+1:]...)
			break
		}
	}
	o := jsonx.NewObject()
	o.Set("type", "live_close")
	o.Set("sid", sid)
	h.toHostLocked(o)
	h.mu.Unlock()
	c.wait()
}

// jsString is String(v) for the comparisons here ("undefined" for a
// missing key).
func jsString(v any, present bool) string {
	if !present {
		return "undefined"
	}
	if a, ok := v.([]any); ok {
		parts := make([]string, len(a))
		for i, e := range a {
			if e != nil {
				parts[i] = jsString(e, true)
			}
		}
		return strings.Join(parts, ",")
	}
	return jsonx.ToString(v)
}
