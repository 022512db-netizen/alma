package mcpclient

import (
	"context"
	"net/http"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
)

// Group is the route group's kill-switch name. While it is on, Go owns the
// MCP connections (Node's MCPClientManager forwards to it); while it is off
// Node keeps them, and nothing here runs.
const Group = "mcp-client"

// Register adds /api/mcp-client/* (in Express's order).
func Register(r *router.Registry, m *Manager) {
	r.Handle(http.MethodGet, "/api/mcp-client/status", Group, false, func(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
		o := jsonx.NewObject()
		o.Set("servers", m.View().Status())
		httpx.JSON(w, r, 200, o)
		return nil
	})
	r.Handle(http.MethodGet, "/api/mcp-client/tools", Group, false, func(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
		list := []any{}
		for _, sv := range m.View().Servers {
			for _, t := range sv.Tools {
				name, _ := t.Val("name").(string)
				e := jsonx.NewObject()
				e.Set("id", ToolID(sv.Name, name))
				e.Set("serverName", sv.Name)
				e.Set("name", name)
				e.Set("description", toolDescription(t, sv.Name))
				if in, ok := t.Get("inputSchema"); ok {
					e.Set("inputSchema", in)
				}
				list = append(list, e)
			}
		}
		o := jsonx.NewObject()
		o.Set("tools", list)
		httpx.JSON(w, r, 200, o)
		return nil
	})
	r.Handle(http.MethodGet, "/api/mcp-client/resources", Group, false, func(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
		list := []any{}
		for _, sv := range m.View().Servers {
			if !sv.Initialized {
				continue
			}
			for _, res := range sv.Resources {
				uri, _ := res.Val("uri").(string)
				e := jsonx.NewObject()
				e.Set("id", ToDNSFormat(sv.Name)+"__"+EncodeURIComponent(uri))
				e.Set("serverName", sv.Name)
				copyKeys(e, res, "uri", "name", "title", "description", "mimeType", "size", "annotations")
				list = append(list, e)
			}
		}
		o := jsonx.NewObject()
		o.Set("resources", list)
		httpx.JSON(w, r, 200, o)
		return nil
	})
	r.Handle(http.MethodGet, "/api/mcp-client/resources/:serverName", Group, false, func(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
		name := router.Param(r, "serverName")
		list := []any{}
		for _, sv := range m.View().Servers {
			if sv.Name == name {
				list = objs(sv.Resources)
				break
			}
		}
		o := jsonx.NewObject()
		o.Set("resources", list)
		httpx.JSON(w, r, 200, o)
		return nil
	})
	r.Handle(http.MethodGet, "/api/mcp-client/resource-templates", Group, false, func(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
		list := []any{}
		for _, sv := range m.View().Servers {
			if !sv.Initialized {
				continue
			}
			for _, t := range sv.ResourceTemplates {
				ut, _ := t.Val("uriTemplate").(string)
				e := jsonx.NewObject()
				e.Set("id", ToDNSFormat(sv.Name)+"__"+EncodeURIComponent(ut))
				e.Set("serverName", sv.Name)
				copyKeys(e, t, "uriTemplate", "name", "title", "description", "mimeType", "annotations")
				list = append(list, e)
			}
		}
		o := jsonx.NewObject()
		o.Set("templates", list)
		httpx.JSON(w, r, 200, o)
		return nil
	})
	r.Handle(http.MethodPost, "/api/mcp-client/resources/read", Group, true, func(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
		server, uri, ok := resourceArgs(w, r, body, over)
		if !ok {
			return httpx.ErrDefer
		}
		if server == "" {
			return nil
		}
		content, err := m.ReadResource(r.Context(), server, uri)
		if err != nil {
			httpx.Error(w, r, 500, err.Error())
			return nil
		}
		o := jsonx.NewObject()
		o.Set("content", content)
		httpx.JSON(w, r, 200, o)
		return nil
	})
	r.Handle(http.MethodPost, "/api/mcp-client/resources/subscribe", Group, true, func(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
		server, uri, ok := resourceArgs(w, r, body, over)
		if !ok {
			return httpx.ErrDefer
		}
		if server == "" {
			return nil
		}
		if err := m.Subscribe(r.Context(), server, uri); err != nil {
			httpx.Error(w, r, 500, err.Error())
			return nil
		}
		httpx.JSON(w, r, 200, success())
		return nil
	})
	r.Handle(http.MethodDelete, "/api/mcp-client/resources/subscribe", Group, true, func(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
		server, uri, ok := resourceArgs(w, r, body, over)
		if !ok {
			return httpx.ErrDefer
		}
		if server == "" {
			return nil
		}
		m.Unsubscribe(r.Context(), server, uri)
		httpx.JSON(w, r, 200, success())
		return nil
	})
	r.Handle(http.MethodPost, "/api/mcp-client/refresh", Group, false, func(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
		// The refresh outlives a client that hangs up, as Node's does.
		_ = m.Refresh(context.WithoutCancel(r.Context()))
		o := success()
		o.Set("servers", m.View().Status())
		httpx.JSON(w, r, 200, o)
		return nil
	})
	r.Handle(http.MethodPost, "/api/mcp-client/reconnect/:name", Group, false, func(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
		ok, msg := m.Reconnect(context.WithoutCancel(r.Context()), router.Param(r, "name"))
		if ok {
			o := success()
			o.Set("servers", m.View().Status())
			httpx.JSON(w, r, 200, o)
			return nil
		}
		o := jsonx.NewObject()
		o.Set("success", false)
		o.Set("error", msg)
		httpx.JSON(w, r, 400, o)
		return nil
	})
}

func success() *jsonx.Object {
	o := jsonx.NewObject()
	o.Set("success", true)
	return o
}

// copyKeys copies the keys src has (an undefined value is left out, as
// res.json drops it).
func copyKeys(dst, src *jsonx.Object, keys ...string) {
	for _, k := range keys {
		if v, ok := src.Get(k); ok {
			dst.Set(k, v)
		}
	}
}

// resourceArgs reads {serverName, uri}. ok=false defers to Node (a body
// express.json reads differently, or values that are not strings); an
// empty server with ok=true means the 400 was sent.
func resourceArgs(w http.ResponseWriter, r *http.Request, body []byte, over bool) (server, uri string, ok bool) {
	b, ok := httpx.JSONBody(r, body, over)
	if !ok {
		return "", "", false
	}
	sv, uv := b.Val("serverName"), b.Val("uri")
	if !jsonx.Truthy(sv) || !jsonx.Truthy(uv) {
		httpx.Error(w, r, 400, "serverName and uri are required")
		return "", "", true
	}
	s, ok1 := sv.(string)
	u, ok2 := uv.(string)
	if !ok1 || !ok2 {
		return "", "", false
	}
	return s, u, true
}
