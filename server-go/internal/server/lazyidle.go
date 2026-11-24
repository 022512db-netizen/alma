package server

// G19b: answers Go gives while the lazy Node child is idle — what a Node
// started now would answer, since nothing it holds in memory exists yet
// (lazyBootNeed already woke it for every launch where it would). Each
// group has a kill switch, ALMA_NODE_GEN_LAZY_<GROUP>=1, which sends the
// call to Node (and so starts it) as before:
//
//   - ACTIVITY: the activity recorder's state without ensure (no store,
//     no recorder: Node makes them only on auto-start or ensure);
//   - RELAY: the live part of the Remote Access status (the relay client
//     stopped, no LAN direct, no phone presence, the paired phones from
//     mobile_push_devices);
//   - PIP: GET /api/pip/state, POST /api/pip/hide and /api/pip/invalidate
//     on an empty PiP stack;
//   - HERDR: the herdr mute and pin notifications (Node's herdr service
//     reads both files when it starts) — in nodebridge (b33.go).

import (
	"context"
	"net/http"
	"os"
	"time"

	"github.com/yetone/alma/server-go/internal/health"
	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/mobilepush"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/router"
)

// lazyIdleOn: group's idle answer is not killed.
func lazyIdleOn(group string) bool { return os.Getenv("ALMA_NODE_GEN_LAZY_"+group) != "1" }

// idleFor: the child is idle and group answers for it.
func (s *Server) idleFor(group string) bool { return lazyIdleOn(group) && s.nodeIdle() }

// activityState is nodebridge.ActivityState; idle and without ensure,
// go-misc-bridge's answer with no activity services:
// {ensureError: null, store: false, recorder: null}.
func (s *Server) activityState(ctx context.Context, ensure bool) (nodebridge.ActivityState, error) {
	if !ensure && s.idleFor("ACTIVITY") {
		return nodebridge.ActivityState{}, nil
	}
	return s.Bridge.ActivityState(ctx, ensure)
}

// mobilePresenceRecent is MOBILE_PRESENCE_RECENT_WINDOW_MS.
const mobilePresenceRecent = 45 * time.Second

// mobileRelayLive is nodebridge.MobileRelayLive; idle, Node's
// getMobileRelayLiveStatus with no relay client, no LAN direct and no
// phone presence. A sync is answered too unless the settings it applies
// make Node start something (the relay, the team host): then Node runs.
func (s *Server) mobileRelayLive(ctx context.Context, sync bool, extra *jsonx.Object) (*jsonx.Object, error) {
	if live, ok := s.idleRelayLive(ctx, sync, extra); ok {
		return live, nil
	}
	return s.Bridge.MobileRelayLive(ctx, sync, extra)
}

func (s *Server) idleRelayLive(ctx context.Context, sync bool, extra *jsonx.Object) (*jsonx.Object, bool) {
	if !s.idleFor("RELAY") {
		return nil, false
	}
	// B17: the Go runtime's status, which Node's link would show as is
	// (a stopped relay can still carry its last error and phone activity).
	var lastError, connectedAt any
	var tunnels, relaySeen float64
	if v := field(extra, "relay"); v != nil {
		rs, ok := jsonx.AsObject(v)
		if !ok || field(rs, "state") != "stopped" {
			return nil, false
		}
		lastError, connectedAt = field(rs, "lastError"), field(rs, "connectedAt")
		tunnels, _ = field(rs, "activeTunnels").(float64)
		relaySeen, _ = field(rs, "lastPhoneActivityAt").(float64)
	}
	if sync {
		st, err := s.Settings.Stored(ctx)
		if err != nil || nodeServiceReason(st, s.nodeEnvOn("ALMA_NATIVE_BUNDLE"), s.feishuBotGo(), s.discordBotGo()) != "" {
			return nil, false
		}
	}
	db := s.DB()
	if db == nil {
		return nil, false
	}
	phones, err := mobilepush.PairedPhones(ctx, db)
	if err != nil {
		return nil, false
	}
	devices := make([]any, len(phones))
	last := relaySeen
	for i, p := range phones {
		devices[i] = p
		if t, ok := p.Val("lastSeenAt").(float64); ok && t > last {
			last = t
		}
	}
	ph := jsonx.NewRecord(3)
	if last > 0 {
		ph.Set("connectedNow", tunnels > 0 || float64(time.Now().UnixMilli())-last < float64(mobilePresenceRecent.Milliseconds()))
		ph.Set("lastSeenAt", last)
	} else {
		ph.Set("connectedNow", tunnels > 0)
		ph.Set("lastSeenAt", nil)
	}
	ph.Set("devices", devices)
	live := jsonx.NewRecord(6)
	live.Set("autoDeviceName", health.AutoDeviceName())
	live.Set("state", "stopped")
	live.Set("lastError", lastError)
	live.Set("connectedAt", connectedAt)
	live.Set("phones", ph)
	live.Set("lanFirewall", nil)
	return live, true
}

// pipIdleGroup is the router group of the idle PiP answers
// (ALMA_GO_ROUTES=-pip-idle, or ALMA_NODE_GEN_LAZY_PIP=1).
const pipIdleGroup = "pip-idle"

// registerLazyIdle registers the PiP routes Go answers while Node is
// idle; with Node running (or asked for) they go to Node.
func (s *Server) registerLazyIdle(r *router.Registry) {
	r.Handle(http.MethodGet, "/api/pip/state", pipIdleGroup, false, s.pipState)
	r.Handle(http.MethodPost, "/api/pip/hide", pipIdleGroup, true, s.pipHide)
	r.Handle(http.MethodPost, "/api/pip/invalidate", pipIdleGroup, true, s.pipInvalidate)
}

// pipBody is express.json()'s req.body for the PiP routes: an empty body
// is {}; ok=false for a body this port leaves to Node.
func pipBody(r *http.Request, b []byte, over bool) (*jsonx.Object, bool) {
	if len(b) == 0 && !over && r.Header.Get("Content-Encoding") == "" {
		return jsonx.NewObject(), true
	}
	return httpx.JSONBody(r, b, over)
}

// GET /api/pip/state on an empty stack.
func (s *Server) pipState(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	if !s.idleFor("PIP") {
		return httpx.ErrDefer
	}
	o := jsonx.NewRecord(4)
	o.Set("open", false)
	o.Set("activeItemId", nil)
	o.Set("items", []any{})
	o.Set("bounds", nil)
	httpx.JSON(w, r, http.StatusOK, o)
	return nil
}

// POST /api/pip/hide: hidePipStack on an empty stack does nothing.
func (s *Server) pipHide(w http.ResponseWriter, r *http.Request, b []byte, over bool) error {
	if !s.idleFor("PIP") {
		return httpx.ErrDefer
	}
	if _, ok := pipBody(r, b, over); !ok {
		return httpx.ErrDefer
	}
	o := jsonx.NewRecord(2)
	o.Set("ok", true)
	o.Set("open", false)
	httpx.JSON(w, r, http.StatusOK, o)
	return nil
}

// POST /api/pip/invalidate: nothing to retire on an empty stack.
func (s *Server) pipInvalidate(w http.ResponseWriter, r *http.Request, b []byte, over bool) error {
	if !s.idleFor("PIP") {
		return httpx.ErrDefer
	}
	in, ok := pipBody(r, b, over)
	if !ok {
		return httpx.ErrDefer
	}
	if !jsonx.Truthy(in.Val("id")) && !jsonx.Truthy(in.Val("threadId")) {
		httpx.Error(w, r, http.StatusBadRequest, "id or threadId is required")
		return nil
	}
	o := jsonx.NewRecord(2)
	o.Set("ok", true)
	o.Set("items", []any{})
	httpx.JSON(w, r, http.StatusOK, o)
	return nil
}
