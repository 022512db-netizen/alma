package server

// G22: the plugin reads of a lazy Node child that is idle. lazyBootNeed
// starts Node at boot whenever a plugin it would activate is on disk, so an
// idle child's plugin host, a Node started now, holds no activated plugin:
//
//   - GET /api/plugin-sign-in/prompts, /api/plugins/ui-host,
//     /api/plugins/commands and /api/plugin-themes answer what only
//     activated plugins fill: no prompt, no status-bar item, no command, no
//     theme (themeManager's currentThemeId starts null);
//   - the B94 host's "state" with no plugin on disk at all is a loaded host
//     with an empty map and no known updates, so GET /api/plugins,
//     /api/plugins/updates/known and the others built on it are Go's; the
//     "set-updates" of an empty list (GET /api/plugins/updates over no
//     plugin) is setKnownUpdates([]) and its broadcast.
//
// Kill switch ALMA_NODE_GEN_LAZY_PLUGINS=1.

import (
	"context"
	"net/http"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/plugins"
	"github.com/yetone/alma/server-go/internal/pluginspath"
	"github.com/yetone/alma/server-go/internal/router"
)

// pluginsIdle: Node is idle and none of the plugins on disk is enabled.
func (s *Server) pluginsIdle(ctx context.Context) bool {
	if !s.idleFor("PLUGINS") || plugins.SetKill() {
		return false
	}
	dir, ok := pluginspath.Dir()
	return ok && plugins.ReadSet(ctx, s.DB(), dir).Empty()
}

// pluginsHost is the B94 host: the idle answers above, else Node's.
func (s *Server) pluginsHost(ctx context.Context, op string, args *jsonx.Object) (*jsonx.Object, error) {
	if o, ok := s.pluginsHostIdle(ctx, op, args); ok {
		return o, nil
	}
	return s.Bridge.Plugins(ctx, op, args)
}

func (s *Server) pluginsHostIdle(ctx context.Context, op string, args *jsonx.Object) (*jsonx.Object, bool) {
	if op != "state" && op != "set-updates" {
		return nil, false
	}
	if !s.idleFor("PLUGINS") || plugins.SetKill() {
		return nil, false
	}
	// G23 (g23_pluginhost.go): the boot scan's host, disabled plugins
	// included; the rule below only while it holds no known update.
	if o, ok, held := s.pluginHostIdle(ctx, op, args); ok || held {
		return o, ok
	}
	dir, ok := pluginspath.Dir()
	if !ok || !plugins.NoneOnDisk(dir) {
		return nil, false
	}
	switch op {
	case "state":
		o := jsonx.NewRecord(3)
		o.Set("initialized", true)
		o.Set("plugins", []any{})
		o.Set("knownUpdates", []any{})
		return o, true
	default: // set-updates
		if u, ok := args.Val("updates").([]any); !ok || len(u) != 0 {
			return nil, false
		}
		msg := jsonx.NewRecord(2)
		msg.Set("type", "plugin_updates_available")
		msg.Set("data", []any{})
		s.syncBroadcast("settings", []byte(jsonx.MarshalString(msg)))
		return jsonx.NewObject(), true
	}
}

// registerPluginsIdle adds the routes only Node serves otherwise.
func (s *Server) registerPluginsIdle(r *router.Registry) {
	r.Handle(http.MethodGet, "/api/plugin-sign-in/prompts", g22IdleGroup, false, s.pluginsIdleRead(func() any {
		o := jsonx.NewRecord(1)
		o.Set("prompts", []any{})
		return o
	}))
	r.Handle(http.MethodGet, "/api/plugins/ui-host", g22IdleGroup, false, s.pluginsIdleRead(func() any {
		bar := jsonx.NewRecord(1)
		bar.Set("items", []any{})
		o := jsonx.NewRecord(3)
		o.Set("version", 2.0) // PLUGIN_UI_HOST_VERSION
		o.Set("socket", "/ws/plugins")
		o.Set("statusBar", bar)
		return o
	}))
	r.Handle(http.MethodGet, "/api/plugins/commands", g22IdleGroup, false, s.pluginsIdleRead(func() any {
		return []any{}
	}))
	r.Handle(http.MethodGet, "/api/plugin-themes", g22IdleGroup, false, s.pluginsIdleRead(func() any {
		o := jsonx.NewRecord(4)
		o.Set("themes", []any{})
		o.Set("darkThemes", []any{})
		o.Set("lightThemes", []any{})
		o.Set("currentThemeId", nil)
		return o
	}))
}

func (s *Server) pluginsIdleRead(answer func() any) router.Handler {
	return func(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
		if !s.pluginsIdle(r.Context()) {
			return httpx.ErrDefer
		}
		httpx.JSON(w, r, http.StatusOK, answer())
		return nil
	}
}
