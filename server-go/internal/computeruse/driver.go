package computeruse

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/router"
)

// The manager's timeouts (computerUseManager.ts); tests shorten them.
var (
	connectTimeout  = 4 * time.Second
	requestTimeout  = 20 * time.Second
	shotTimeout     = 30 * time.Second
	shutdownTimeout = 2 * time.Second
)

// Driver serves the /api/computer-use routes that drive the Swift helper
// daemon. It talks to the daemon over a connection of its own (the daemon
// serves every connection); Node keeps the daemon's lifetime (Daemon makes
// sure one is running and says where its socket is, Shutdown stops it) and
// the Computer-Use PIP (Activity).
type Driver struct {
	Daemon   func(ctx context.Context, ensure bool) (nodebridge.CUDaemon, error)
	Shutdown func(ctx context.Context) error
	Activity func(ctx context.Context, opts *jsonx.Object) error
	// GOOS is runtime.GOOS unless a test sets it.
	GOOS string

	mu   sync.Mutex
	conn *conn
}

func (d *Driver) goos() string {
	if d.GOOS != "" {
		return d.GOOS
	}
	return runtime.GOOS
}

// nodePlatform is process.platform.
func nodePlatform(goos string) string {
	switch goos {
	case "windows":
		return "win32"
	case "ios":
		return "darwin"
	}
	return goos
}

// arg builds one daemon request's arguments from the request body.
type arg func(b *jsonx.Object) any

// passBody is req.body || {}.
func passBody(b *jsonx.Object) any { return b }

// pick copies the named fields that are present (an undefined field drops
// out of JSON.stringify).
func pick(dst, b *jsonx.Object, keys ...string) {
	for _, k := range keys {
		if v, ok := b.Get(k); ok {
			dst.Set(k, v)
		}
	}
}

// orEmpty is b[k] ?? ”.
func orEmpty(b *jsonx.Object, k string) any {
	if v := b.Val(k); v != nil {
		return v
	}
	return ""
}

func notFalse(b *jsonx.Object, k string) bool { return b.Val(k) != false }

type route struct {
	method, path, cmd string
	body              bool
	args              arg
	activity          bool
}

func routes() []route {
	get := func(path, cmd string) route {
		return route{method: http.MethodGet, path: path, cmd: cmd, args: func(*jsonx.Object) any { return jsonx.NewObject() }}
	}
	post := func(path, cmd string, args arg, activity bool) route {
		return route{method: http.MethodPost, path: path, cmd: cmd, body: true, args: args, activity: activity}
	}
	const p = "/api/computer-use/"
	return []route{
		get(p+"ping", "ping"),
		get(p+"permissions", "permissions"),
		{method: http.MethodPost, path: p + "grant", cmd: "grant", args: func(*jsonx.Object) any { return jsonx.NewObject() }},
		get(p+"apps", "apps"),
		post(p+"list_apps", "list_apps", passBody, false),
		post(p+"launch_app", "launch_app", func(b *jsonx.Object) any {
			o := jsonx.NewObject()
			pick(o, b, "bundle")
			o.Set("activates", b.Val("activates") == true)
			return o
		}, true),
		post(p+"windows", "windows", passBody, false),
		post(p+"snap", "snap", passBody, false),
		post(p+"get_app_state", "get_app_state", passBody, true),
		post(p+"click", "click", passBody, true),
		post(p+"perform_secondary_action", "perform_secondary_action", passBody, true),
		post(p+"drag", "drag", passBody, true),
		post(p+"type", "type", func(b *jsonx.Object) any {
			o := jsonx.NewObject()
			pick(o, b, "ref")
			o.Set("text", orEmpty(b, "text"))
			o.Set("replace", notFalse(b, "replace"))
			o.Set("show_cursor", notFalse(b, "show_cursor"))
			return o
		}, true),
		post(p+"type_text", "type_text", func(b *jsonx.Object) any {
			o := jsonx.NewObject()
			o.Set("text", orEmpty(b, "text"))
			pick(o, b, "pid", "bundle", "ref", "input_method")
			o.Set("show_cursor", notFalse(b, "show_cursor"))
			return o
		}, true),
		post(p+"press", "press", func(b *jsonx.Object) any {
			o := jsonx.NewObject()
			pick(o, b, "ref", "key")
			o.Set("show_cursor", notFalse(b, "show_cursor"))
			return o
		}, true),
		post(p+"press_key", "press_key", func(b *jsonx.Object) any {
			o := jsonx.NewObject()
			pick(o, b, "key", "pid")
			return o
		}, true),
		post(p+"set_value", "set_value", func(b *jsonx.Object) any {
			o := jsonx.NewObject()
			pick(o, b, "ref", "value")
			return o
		}, true),
		post(p+"select_text", "select_text", func(b *jsonx.Object) any {
			o := jsonx.NewObject()
			pick(o, b, "ref")
			o.Set("text", orEmpty(b, "text"))
			pick(o, b, "prefix", "suffix", "selection_type")
			return o
		}, false),
		post(p+"scroll", "scroll", func(b *jsonx.Object) any {
			o := jsonx.NewObject()
			pick(o, b, "ref", "direction")
			if v := b.Val("pages"); v != nil {
				o.Set("pages", v)
			} else {
				o.Set("pages", 1.0)
			}
			o.Set("show_cursor", notFalse(b, "show_cursor"))
			return o
		}, true),
		post(p+"lens", "lens", func(b *jsonx.Object) any {
			o := jsonx.NewObject()
			pick(o, b, "enabled")
			return o
		}, false),
		post(p+"raise", "raise", passBody, true),
		post(p+"shot", "shot", passBody, false),
	}
}

// Register adds the routes.
func (d *Driver) Register(r *router.Registry) {
	r.Handle(http.MethodGet, "/api/computer-use/status", Group, false, d.status)
	for _, rt := range routes() {
		r.Handle(rt.method, rt.path, Group, rt.body, d.handler(rt))
	}
	r.Handle(http.MethodPost, "/api/computer-use/shutdown", Group, false, d.shutdown)
}

// status is GET /api/computer-use/status.
func (d *Driver) status(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	if d.Daemon == nil {
		return httpx.ErrDefer
	}
	info, err := d.Daemon(r.Context(), false)
	if err != nil {
		return httpx.ErrDefer
	}
	o := jsonx.NewObject()
	o.Set("available", d.goos() == "darwin" && info.HelperPath != nil)
	if info.HelperPath != nil {
		o.Set("helper_path", *info.HelperPath)
	} else {
		o.Set("helper_path", nil)
	}
	o.Set("platform", nodePlatform(d.goos()))
	httpx.JSON(w, r, 200, o)
	return nil
}

// driverBody is req.body for the routes that read it: {} for an empty body;
// anything express.json would not have made an object of is Node's.
func driverBody(r *http.Request, raw []byte, over bool) (*jsonx.Object, bool) {
	if over {
		return nil, false
	}
	if len(raw) == 0 && r.Header.Get("Content-Encoding") == "" {
		return jsonx.NewObject(), true
	}
	return httpx.JSONBody(r, raw, over)
}

func (d *Driver) handler(rt route) router.Handler {
	return func(w http.ResponseWriter, r *http.Request, raw []byte, over bool) error {
		if d.Daemon == nil || (rt.activity && d.Activity == nil) {
			return httpx.ErrDefer
		}
		b := jsonx.NewObject()
		if rt.body {
			var ok bool
			if b, ok = driverBody(r, raw, over); !ok {
				return httpx.ErrDefer
			}
		}
		args := rt.args(b)
		if rt.activity {
			// The CU_ACTION_PATHS middleware: bundle/pid scope the PIP mirror.
			o := jsonx.NewObject()
			if v := b.Val("threadId"); jsonx.Truthy(v) {
				o.Set("threadId", v)
			}
			if v, ok := b.Val("bundle").(string); ok {
				o.Set("bundle", v)
			}
			if v, ok := b.Val("pid").(float64); ok {
				o.Set("pid", v)
			}
			_ = d.Activity(r.Context(), o)
		}
		timeout := requestTimeout
		if rt.cmd == "get_app_state" || rt.cmd == "shot" {
			timeout = shotTimeout
		}
		res, deferred := d.call(r.Context(), rt.cmd, args, timeout)
		if deferred {
			// Node's middleware notes the action again, which only
			// refreshes the PIP's idle timer.
			return httpx.ErrDefer
		}
		send(w, r, res)
		return nil
	}
}

// UnsupportedPlatformMessage is the error off macOS, pointing a web page
// (a cloud desktop or video stream too) at the built-in browser's trusted
// mouse and keys (Discord: Hileb).
const UnsupportedPlatformMessage = "computer-use is macOS only (v1). For a web page, including a remote desktop or video stream shown in one, open it in the built-in browser and use its mouse and keys: `alma iab screenshot`, then `alma iab cua click <x> <y>`, `alma iab cua type <text>`, `alma iab cua keypress <key[+key]>` (see the browser skill)."

// call is computerUseManager.call: deferred=true (nothing was sent) when the
// bridge to Node fails.
func (d *Driver) call(ctx context.Context, cmd string, args any, timeout time.Duration) (result, bool) {
	if d.goos() != "darwin" {
		return result{err: newCUError("unsupported_platform", UnsupportedPlatformMessage)}, false
	}
	c, res, deferred := d.connect(ctx)
	if c == nil {
		return res, deferred
	}
	return c.request(cmd, args, timeout), false
}

// connect is ensureConnected for Go's own connection.
func (d *Driver) connect(ctx context.Context) (*conn, result, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.conn != nil && d.conn.usable() {
		return d.conn, result{}, false
	}
	info, err := d.Daemon(ctx, true)
	if err != nil {
		return nil, result{}, true
	}
	if info.Error != nil {
		return nil, result{err: payloadError(info.Error, true)}, false
	}
	if info.HasFailure {
		return nil, result{err: &cuError{Message: info.Failure, Internal: true}}, false
	}
	nc, err := net.DialTimeout("unix", info.SocketPath, connectTimeout)
	if err != nil {
		return nil, result{err: newCUError("helper_unreachable", fmt.Sprintf("Failed to connect to computer-use daemon at %s: %s", info.SocketPath, dialError(err)))}, false
	}
	d.conn = newConn(nc)
	return d.conn, result{}, false
}

// dialError reads as Node's connect error ("Error: connect ENOENT <path>").
func dialError(err error) string {
	s := err.Error()
	code := "ECONNREFUSED"
	if strings.Contains(s, "no such file") {
		code = "ENOENT"
	}
	if op, ok := err.(*net.OpError); ok && op.Addr != nil {
		return "Error: connect " + code + " " + op.Addr.String()
	}
	return "Error: " + s
}

// fourxx are the codes cuSend answers 400 for.
var fourxx = []string{"ax_not_granted", "sc_not_granted", "invalid_arg", "app_not_found", "element_not_found", "ref_stale", "action_unsupported", "unsupported_platform"}

// send is cuSend.
func send(w http.ResponseWriter, r *http.Request, res result) {
	if e := res.err; e != nil {
		o := jsonx.NewObject()
		if e.Internal {
			msg := e.Message
			if msg == "" {
				msg = "computer-use failed"
			}
			o.Set("error", msg)
			o.Set("code", "internal")
			httpx.JSON(w, r, 500, o)
			return
		}
		status := 500
		for _, c := range fourxx {
			if e.codeIs(c) {
				status = 400
			}
		}
		o.Set("error", e.Message)
		if e.HasCode {
			o.Set("code", e.Code)
		}
		if e.HasHint {
			o.Set("hint", e.Hint)
		}
		httpx.JSON(w, r, status, o)
		return
	}
	if !res.has {
		// res.json(undefined): the JSON type and no body.
		h := w.Header()
		httpx.Common(h)
		h.Set("Content-Type", "application/json; charset=utf-8")
		h.Set("Content-Length", "0")
		w.WriteHeader(200)
		return
	}
	httpx.JSON(w, r, 200, res.data)
}

// shutdown is POST /api/computer-use/shutdown: Node stops the daemon it
// keeps (computerUseManager.shutdown(), which never fails the route), and
// Go drops its own connection.
func (d *Driver) shutdown(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	if d.Shutdown == nil {
		return httpx.ErrDefer
	}
	if err := d.Shutdown(r.Context()); err != nil {
		return httpx.ErrDefer
	}
	d.mu.Lock()
	c := d.conn
	d.conn = nil
	d.mu.Unlock()
	if c != nil {
		c.close(newCUError("helper_stopped", "daemon stopped."))
	}
	o := jsonx.NewObject()
	o.Set("shut_down", true)
	httpx.JSON(w, r, 200, o)
	return nil
}
