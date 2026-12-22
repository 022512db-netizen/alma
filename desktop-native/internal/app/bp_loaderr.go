package app

// A page the built-in browser couldn't load says why. WebView2 and
// WebKitGTK draw an error page of their own; WKWebView draws nothing, so
// on macOS a failed load (a refused connection, a timeout, an address no
// route reaches) left the previous page or a blank one, with nothing to go
// on (Discord: soulz, a tailnet address). The reason is logged everywhere.

import (
	"html"
	"log"
	"runtime"
	"strconv"
	"strings"

	"github.com/egoist/mygo"

	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// bpIInspect is lucide's square-mouse-pointer, the guest menu's Inspect.
var bpIInspect = lucide(`<path d="M12.034 12.681a.498.498 0 0 1 .647-.647l9 3.5a.5.5 0 0 1-.033.943l-3.444 1.068a1 1 0 0 0-.66.66l-1.067 3.443a.5.5 0 0 1-.943.033z"></path><path d="M21 11V5a2 2 0 0 0-2-2H5a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h6"></path>`)

// bpLoadFailed answers a tab's failed load: logs it and, where the engine
// shows nothing, shows the error page. committed is the URL the page is
// at now: a load that failed after it committed (the page is there, partly
// loaded) keeps its page. Main thread.
func (a *App) bpLoadFailed(t *bpTab, e *mygo.LoadError, committed string) {
	if e == nil {
		return
	}
	log.Printf("[browser] load failed: %s: %s (%d)", e.URL, e.Description, e.Code)
	if !bpOwnErrorPage(runtime.GOOS, e, committed) || t.view == nil || t.view.IsDestroyed() {
		return
	}
	t.failed = e.URL
	v, doc := t.view, bpLoadErrHTML(e)
	go v.Page().LoadHTML(doc, "") // about:blank: the address bar keeps the URL (bpWire's refresh)
}

// bpOwnErrorPage reports whether the failure gets Alma's error page: on
// macOS, for an http(s) load that never committed, but a certificate
// error, whose question (bp_cert.go) reloads the page once answered.
func bpOwnErrorPage(goos string, e *mygo.LoadError, committed string) bool {
	if goos != "darwin" || e.URL == "" || e.URL == committed {
		return false
	}
	if !strings.HasPrefix(e.URL, "http://") && !strings.HasPrefix(e.URL, "https://") {
		return false
	}
	// NSURLErrorServerCertificate… and NSURLErrorClientCertificate…
	if e.Code <= -1200 && e.Code >= -1206 {
		return false
	}
	return true
}

// bpLoadFailure is e when it left no page, else nil: a load that broke off
// after its page was there keeps it, and WebView2 also calls an HTTP error
// (404) with a page of its own a failure, of an unknown kind (0). There
// Edge's error page commits like any other, so only the kind tells.
func bpLoadFailure(goos string, e *mygo.LoadError, committed bool) *mygo.LoadError {
	if e == nil || (goos == "windows" && e.Code == 0) || (goos != "windows" && committed) {
		return nil
	}
	return e
}

// bpViewErr is a load that never started: the web view could not be made,
// or refused the address.
func bpViewErr(u string, err error) *mygo.LoadError {
	e := &mygo.LoadError{URL: u}
	if err != nil {
		e.Description = err.Error()
	}
	return e
}

// bpWebView2Errs says WebView2's COREWEBVIEW2_WEB_ERROR_STATUS in words;
// it gives no description of its own.
var bpWebView2Errs = map[int]string{
	1: "The certificate is for another address.", 2: "The certificate has expired.", 3: "The client certificate has errors.",
	4: "The certificate was revoked.", 5: "The certificate is invalid.", 6: "The server is unreachable.", 7: "The connection timed out.",
	8: "The server's answer is not valid HTTP.", 9: "The connection was aborted.", 10: "The connection was reset.",
	11: "The internet connection was lost.", 12: "Could not connect to the server.", 13: "The host name could not be found.",
	15: "The redirect failed.", 17: "The server asks to sign in.", 18: "The proxy asks to sign in.",
}

// bpLoadFailureText says a failed load to the agent that asked for it
// (alma iab goto): the reason, and the address that failed, which a
// redirect can make another than the one asked for.
func bpLoadFailureText(goos string, e *mygo.LoadError) string {
	why := strings.TrimSpace(e.Description)
	if goos == "windows" && bpWebView2Errs[e.Code] != "" {
		why = bpWebView2Errs[e.Code]
	}
	s := "The page failed to load"
	if e.URL != "" {
		s += " (" + e.URL + ")"
	}
	if why != "" {
		s += ": " + why
	}
	return s
}

// bpLoadErrHTML is the error page: what failed, why, and a Try Again that
// loads the address afresh (a reload would load this page again).
func bpLoadErrHTML(e *mygo.LoadError) string {
	esc := html.EscapeString
	title := i18n.T("browser.loadFailed", "Can't open this page")
	desc := strings.TrimSpace(e.Description)
	if desc == "" {
		desc = i18n.T("browser.loadFailedUnknown", "The page didn't load.")
	}
	why := desc + " (" + strconv.Itoa(e.Code) + ")"
	retry := i18n.T("browser.tryAgain", "Try Again")
	return `<!doctype html><html><head><meta charset="utf-8"><title>` + esc(title) + `</title>
<meta name="color-scheme" content="light dark">
<style>
:root{--fg:#1f2328;--muted:#656d76;--line:#d0d7de;--btn:#f6f8fa;--bg:#fff}
@media (prefers-color-scheme:dark){:root{--fg:#e6edf3;--muted:#8d96a0;--line:#30363d;--btn:#21262d;--bg:#0d1117}}
html,body{margin:0;height:100%;background:var(--bg);color:var(--fg);font:14px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif}
main{max-width:520px;margin:0 auto;padding:18vh 24px 24px}
h1{font-size:20px;font-weight:600;margin:0 0 8px}
.url{color:var(--muted);word-break:break-all;margin:0 0 16px}
.why{font:12px/1.5 ui-monospace,SFMono-Regular,Menlo,monospace;color:var(--muted);border:1px solid var(--line);border-radius:6px;padding:8px 10px;margin:0 0 20px;word-break:break-word}
button{font:inherit;color:var(--fg);background:var(--btn);border:1px solid var(--line);border-radius:6px;padding:5px 14px;cursor:pointer}
button:active{transform:scale(.97)}
</style></head><body><main>
<h1>` + esc(title) + `</h1>
<p class="url">` + esc(e.URL) + `</p>
<p class="why">` + esc(why) + `</p>
<button id="retry">` + esc(retry) + `</button>
</main><script>document.getElementById('retry').onclick=function(){location.href=` + bpJSString(e.URL) + `}</script></body></html>`
}

// bpJSString is s as a JavaScript string literal safe inside <script>.
func bpJSString(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "<", `\u003c`, ">", `\u003e`, "\n", `\n`, "\r", `\r`, "\u2028", `\u2028`, "\u2029", `\u2029`)
	return `"` + r.Replace(s) + `"`
}
