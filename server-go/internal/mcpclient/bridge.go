package mcpclient

import (
	"context"
	"errors"
	"io"
	"net/http"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// BridgePath is the internal endpoint Node's MCPClientManager calls when
// the Go server owns the connections (electron/mcp-client.ts, go-bridge(mcp)).
// The caller checks the per-launch secret before ServeBridge.
const BridgePath = "/__alma_go/mcp"

// ServeBridge runs one op for Node: {op, ...} in, 200 {...} or 200
// {error: {message, code?, data?}} out. Every answer carries the state
// after the op (Node keeps the newest by seq).
func (m *Manager) ServeBridge(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(io.LimitReader(r.Body, httpx.BodyLimit))
	if err != nil {
		http.Error(w, "bad body", http.StatusBadRequest)
		return
	}
	v, err := jsonx.Parse(data)
	req, ok := jsonx.AsObject(v)
	if err != nil || !ok {
		http.Error(w, "bad body", http.StatusBadRequest)
		return
	}
	// Node's callers are not cancelled when a socket drops; neither are these.
	ctx := context.WithoutCancel(r.Context())
	str := func(k string) string { s, _ := req.Val(k).(string); return s }
	out := jsonx.NewObject()
	var opErr error
	switch req.Val("op") {
	case "initialize":
		m.Initialize(ctx)
	case "refresh":
		opErr = m.Refresh(ctx)
	case "reconnect":
		ok, msg := m.Reconnect(ctx, str("name"))
		out.Set("success", ok)
		if !ok {
			out.Set("error", msg)
		}
	case "callTool":
		args, has := req.Get("args")
		var res any
		res, opErr = m.CallTool(WithSession(ctx, str("session")), str("serverName"), str("toolName"), args, has)
		if opErr == nil {
			out.Set("result", res)
		}
	case "readResource":
		var res *jsonx.Object
		res, opErr = m.ReadResource(ctx, str("serverName"), str("uri"))
		if opErr == nil {
			out.Set("result", res)
		}
	case "subscribe":
		opErr = m.Subscribe(ctx, str("serverName"), str("uri"))
	case "unsubscribe":
		m.Unsubscribe(ctx, str("serverName"), str("uri"))
	case "state":
	default:
		http.Error(w, "unknown op", http.StatusBadRequest)
		return
	}
	if opErr != nil {
		e := jsonx.NewObject()
		e.Set("message", opErr.Error())
		var me *McpError
		if errors.As(opErr, &me) {
			e.Set("message", me.Message)
			e.Set("code", me.Code)
			if me.Data != nil {
				e.Set("data", me.Data)
			}
		}
		out.Set("error", e)
	}
	out.Set("state", m.View().JSON())
	httpx.JSON(w, r, 200, out)
}
