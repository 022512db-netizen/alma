package turns

// BrowserOpen, BrowserClick, BrowserType and BrowserEval in the native desktop app's
// server: nativeIabBrowser.ts sends each call to the app's in-app browser
// host on /ws/iab-host, which the Go server holds (internal/iabhost). Node
// sets TurnNativeTools.Browser only when its BrowserManager would take that
// path (usesNativeIabBrowser) and ALMA_NODE_BROWSER_TOOLS is not 1; Go then
// asks the hub itself instead of handing the call to /turn/tool, where Node
// would ask the same hub over the bridged socket.
//
// Once a request is sent the call never falls back to Node (it would act on
// the page twice): the host's answer, or its error, is the result.

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// IABHost is the in-app browser host (*iabhost.Hub): iab-native-host.ts's
// isConnected, listTargets and request.
type IABHost interface {
	Connected() bool
	Targets() []any
	Request(ctx context.Context, op string, body any) (int, any)
}

// nativeBrowserHint is NATIVE_BROWSER_FALLBACK_HINT.
const nativeBrowserHint = "To read a page without the browser, use WebFetch; to search, use WebSearch."

type nativeBrowser struct {
	host     IABHost
	thread   string
	ws       string // currentWorkspaceId(), "" for undefined
	resolved bool
	db       func() *sql.DB
}

// workspace is browserManager.ts currentWorkspaceId: the thread's artifact
// workspace when artifacts are on, else its workspace. A database error is
// Node's catch -> undefined.
func (b *nativeBrowser) workspace(ctx context.Context) string {
	if b.resolved {
		return b.ws
	}
	b.resolved = true
	if b.thread == "" || b.db == nil || b.db() == nil {
		return ""
	}
	var enable sql.NullFloat64
	var artifactWS, ws sql.NullString
	err := b.db().QueryRowContext(ctx, `SELECT enable_artifacts, artifact_workspace_id, workspace_id FROM chat_threads WHERE id = ?`, b.thread).
		Scan(&enable, &artifactWS, &ws)
	if err != nil {
		return ""
	}
	if enable.Valid && enable.Float64 == 1 && artifactWS.String != "" {
		b.ws = artifactWS.String
	} else {
		b.ws = ws.String
	}
	return b.ws
}

func iabStr(v any) string {
	s, _ := v.(string)
	return s
}

// iabErrorOf is errorOf: the body's non-empty string error.
func iabErrorOf(o *jsonx.Object) (string, bool) {
	if o == nil {
		return "", false
	}
	s, ok := o.Val("error").(string)
	return s, ok && s != ""
}

// call is NativeIabBrowser.call: one /api/iab/<op> request with the
// thread -> workspace rule. Its errors are the tool's throw.
func (b *nativeBrowser) call(ctx context.Context, op string, kv ...any) (*jsonx.Object, error) {
	if !b.host.Connected() {
		return nil, &nativeToolError{Msg: "Browser tools use the Alma app's in-app browser, which is not connected right now. " + nativeBrowserHint}
	}
	payload := jsonx.NewObject()
	for i := 0; i+1 < len(kv); i += 2 {
		payload.Set(kv[i].(string), kv[i+1])
	}
	if ws := b.workspace(ctx); ws != "" && (op == "navigate" || b.hasTarget(ws)) {
		payload.Set("workspace", ws)
	}
	if b.thread != "" {
		payload.Set("thread", b.thread)
	}
	status, body := b.host.Request(ctx, op, payload)
	o, _ := jsonx.AsObject(body)
	if status >= 400 {
		msg, ok := iabErrorOf(o)
		if !ok {
			msg = "In-app browser " + op + " failed (HTTP " + jsonx.FormatNumber(float64(status)) + ")."
		}
		return nil, &nativeToolError{Msg: msg + " " + nativeBrowserHint}
	}
	if o == nil {
		o = jsonx.NewObject()
	}
	return o, nil
}

func (b *nativeBrowser) hasTarget(ws string) bool {
	for _, t := range b.host.Targets() {
		if o, ok := jsonx.AsObject(t); ok && o.Val("workspaceId") == ws {
			return true
		}
	}
	return false
}

// navigate is NativeIabBrowser.navigate (BrowserOpen).
func (b *nativeBrowser) navigate(ctx context.Context, url string) (any, error) {
	r, err := b.call(ctx, "navigate", "url", url)
	if err != nil {
		return nil, err
	}
	u := iabStr(r.Val("url"))
	if u == "" {
		u = url
	}
	return jsjson.Obj("url", u, "title", iabStr(r.Val("title"))), nil
}

// action is NativeIabBrowser.click / type: a failure is the result.
func (b *nativeBrowser) action(ctx context.Context, op, fallback string, kv ...any) (any, error) {
	r, err := b.call(ctx, op, kv...)
	if err != nil {
		var te *nativeToolError
		if errors.As(err, &te) {
			return jsjson.Obj("success", false, "error", te.Msg), nil
		}
		return nil, err
	}
	if r.Val("success") == false {
		msg, ok := iabErrorOf(r)
		if !ok {
			msg = fallback
		}
		return jsjson.Obj("success", false, "error", msg), nil
	}
	return jsjson.Obj("success", true), nil
}

// evaluate is NativeIabBrowser.evaluate (BrowserEval): every failure, the
// host's included, is the result's error.
func (b *nativeBrowser) evaluate(ctx context.Context, code string) (any, error) {
	fail := func(msg string) (any, error) { return jsjson.Obj("result", "", "error", msg), nil }
	// The host evaluates an expression: a trailing `;` would end it early.
	r, err := b.call(ctx, "eval", "code", strings.TrimRight(jsTrim(code), ";"))
	if err != nil {
		var te *nativeToolError
		if errors.As(err, &te) {
			return fail(te.Msg)
		}
		return nil, err
	}
	if r.Val("success") == false {
		msg, ok := iabErrorOf(r)
		if !ok {
			msg = "Script failed in the page."
		}
		return fail(msg)
	}
	// JSON.stringify(value, null, 2) ?? '': an absent value is undefined.
	v, ok := r.Get("value")
	s, isStr := v.(string)
	switch {
	case !ok:
	case !isStr:
		s = string(jsonx.MarshalIndent(v, "  "))
	}
	return jsjson.Obj("result", s), nil
}

func (t *turn) nativeBrowserFor() *nativeBrowser {
	var h IABHost
	if t.r.IAB != nil {
		h = t.r.IAB()
	}
	if h == nil {
		return nil
	}
	return &nativeBrowser{host: h, thread: t.p.ThreadID, db: t.r.DB}
}

func browserRun(ctx context.Context, b *nativeBrowser, kind string, in *jsjson.Object) (any, error) {
	switch kind {
	case "BrowserOpen":
		return b.navigate(ctx, in.GetString("url"))
	case "BrowserClick":
		sel := in.GetString("selector")
		return b.action(ctx, "click", "Could not click "+sel, "selector", sel)
	case "BrowserType":
		sel := in.GetString("selector")
		press, _ := in.Get("pressEnter")
		return b.action(ctx, "type", "Could not type into "+sel, "selector", sel, "text", in.GetString("text"), "pressEnter", press == true)
	case "BrowserEval":
		return b.evaluate(ctx, in.GetString("code"))
	}
	return nil, errNativeFallback
}
