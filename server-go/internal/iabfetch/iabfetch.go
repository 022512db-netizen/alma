// Package iabfetch is `alma iab fetch` (POST /api/iab/fetch) and the
// headless clipboard (POST /api/iab/clipboard) as the headless server
// answers them (electron/tools/iabFetch.ts, iabManager.fetchUrls and
// clipboardRead/Write over the electron shim).
//
// With the native app connected on /ws/iab-host, each URL loads in one of
// its hidden web views (the "scrape" host op); with no app, or an app that
// cannot, the page comes over plain HTTP and its text is read out of the
// parsed HTML. Whatever this does not reproduce goes to Node (httpx.ErrDefer).
package iabfetch

import (
	"context"
	"math"
	"strconv"
	"strings"
	"sync"

	"github.com/yetone/alma/server-go/internal/htmlmd"
	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/jsurl"
)

const (
	// TextMax and HTMLMax are IAB_FETCH_TEXT_MAX and IAB_FETCH_HTML_MAX.
	TextMax = 40_000
	HTMLMax = 200_000

	defaultTimeoutMs = 30_000
	// hostMaxTimeoutMs is br_iab_scrape.go's brScrapeMaxTimeout.
	hostMaxTimeoutMs = 45_000
	// parallel is br_iab_scrape.go's brScrapeMaxConcurrent.
	parallel = 3
	// httpMaxBytes is what is read of an HTTP body.
	httpMaxBytes     = 5_000_000
	httpMaxTimeoutMs = 10 * 60_000
)

// ReadyJS is IAB_FETCH_READY_JS.
const ReadyJS = "location.protocol !== 'about:' && document.readyState === 'complete'"

// Options is IabFetchOptions as the route hands them over: waitMs and
// timeoutMs as the body has them (clampMs reads them).
type Options struct {
	HTML      bool
	WaitMs    any
	TimeoutMs any
	// Env is the browser environment's name, "" for none.
	Env string
	// WorkspaceID is body.workspace as sent.
	WorkspaceID any
}

// Host is the native app's in-app browser host (iabhost.Hub).
type Host interface {
	Connected() bool
	Targets() []any
	Request(ctx context.Context, op string, body any) (int, any)
}

// clampMs: a finite positive number, rounded and capped; else def.
func clampMs(v any, def, max int) int {
	f, ok := v.(float64)
	if !ok || math.IsNaN(f) || math.IsInf(f, 0) || f <= 0 {
		return def
	}
	r := math.Round(f) // Math.round: f > 0, so half away from zero is half up
	if r > float64(max) {
		return max
	}
	return int(r)
}

// ExtractJS is iabFetchExtractJs: the page script that reads the loaded page.
func ExtractJS(html bool, waitMs any) string {
	wait := clampMs(waitMs, 0, hostMaxTimeoutMs)
	var b strings.Builder
	b.WriteString("(async () => {")
	if wait != 0 {
		b.WriteString(" await new Promise(r => setTimeout(r, " + strconv.Itoa(wait) + "));")
	}
	b.WriteString(" return { url: location.href, title: document.title, text: document.body ? document.body.innerText.slice(0, " + strconv.Itoa(TextMax) + ") : ''")
	if html {
		b.WriteString(", html: document.documentElement ? document.documentElement.outerHTML.slice(0, " + strconv.Itoa(HTMLMax) + ") : ''")
	}
	b.WriteString(" }; })()")
	return b.String()
}

// HostRequest is iabFetchHostRequest: the "scrape" request for url.
func HostRequest(url string, o Options, env string) *jsonx.Object {
	req := jsonx.NewObject()
	req.Set("url", url)
	req.Set("ready", ReadyJS)
	req.Set("extract", ExtractJS(o.HTML, o.WaitMs))
	req.Set("timeoutMs", float64(clampMs(o.TimeoutMs, defaultTimeoutMs, hostMaxTimeoutMs)))
	if env != "" {
		req.Set("env", env)
	}
	return req
}

// BoundEnv is boundEnvOf: the environment the agent's tab is in ("" for
// none). A target or workspace Go cannot compare as Node does defers.
func BoundEnv(targets []any, workspaceID any) (string, error) {
	var t *jsonx.Object
	if jsonx.Truthy(workspaceID) {
		ws, ok := workspaceID.(string)
		if !ok {
			return "", httpx.ErrDefer
		}
		for _, x := range targets {
			o, ok := jsonx.AsObject(x)
			if !ok {
				return "", httpx.ErrDefer
			}
			if id, ok := o.Val("workspaceId").(string); ok && id == ws {
				t = o
				break
			}
		}
	} else if len(targets) == 1 {
		o, ok := jsonx.AsObject(targets[0])
		if !ok {
			return "", httpx.ErrDefer
		}
		t = o
	}
	if t == nil || !jsonx.Truthy(t.Val("env")) {
		return "", nil
	}
	env, ok := t.Val("env").(string)
	if !ok {
		return "", httpx.ErrDefer
	}
	return env, nil
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

// cut is s.slice(0, n); a cut through a surrogate pair defers.
func cut(s string, n int) (string, error) {
	p, ok := htmlmd.UTF16Prefix(s, n)
	if !ok {
		return "", httpx.ErrDefer
	}
	return p, nil
}

func errorResult(url, msg string) *jsonx.Object {
	o := jsonx.NewObject()
	o.Set("url", url)
	o.Set("error", msg)
	return o
}

// hostCannot is HOST_CANNOT_RE: the app cannot fetch at all.
func hostCannot(e string) bool {
	return strings.HasPrefix(e, "No web view is available") || strings.HasPrefix(e, "No in-app browser")
}

// ResultFromHost is resultFromHost: the host's answer as a result, or
// fallback=true (null) when the app cannot fetch it and HTTP should.
func ResultFromHost(url string, status int, body any, html bool) (res *jsonx.Object, fallback bool, err error) {
	b, ok := jsonx.AsObject(body)
	if !ok {
		b = jsonx.NewObject()
	}
	if status == 504 {
		msg := str(b.Val("error"))
		if msg == "" {
			msg = "The page did not load in time."
		}
		return errorResult(url, msg), false, nil
	}
	if status != 200 {
		return nil, true, nil
	}
	if b.Val("success") != true {
		msg := str(b.Val("error"))
		if hostCannot(msg) {
			return nil, true, nil
		}
		if msg == "" {
			msg = "The page failed to load."
		}
		return errorResult(url, msg), false, nil
	}
	v, ok := jsonx.AsObject(b.Val("value"))
	if !ok {
		v = jsonx.NewObject()
	}
	final := str(v.Val("url"))
	if final == "" {
		final = str(b.Val("url"))
	}
	if final == "" {
		final = url
	}
	text, err := cut(str(v.Val("text")), TextMax)
	if err != nil {
		return nil, false, err
	}
	o := jsonx.NewObject()
	o.Set("url", url)
	o.Set("finalUrl", final)
	o.Set("title", str(v.Val("title")))
	o.Set("text", text)
	if html {
		h, err := cut(str(v.Val("html")), HTMLMax)
		if err != nil {
			return nil, false, err
		}
		o.Set("html", h)
	}
	return o, false, nil
}

// HTTPFunc fetches one URL over HTTP (fetchUrlOverHttp).
type HTTPFunc func(ctx context.Context, url string, o Options) (*jsonx.Object, error)

// urlCheck is `new URL(url)` and its protocol: a result for a URL that is
// not fetched (nil for an http(s) one), or ErrDefer when jsurl is unsure.
func urlCheck(url string) (*jsonx.Object, error) {
	u, ok, sure := jsurl.Parse(url)
	if !sure {
		if p, fileOK := plainFileURL(url); fileOK {
			return errorResult(url, "Only http and https URLs can be fetched (got "+p+")."), nil
		}
		return nil, httpx.ErrDefer
	}
	if !ok {
		return errorResult(url, "Invalid URL: "+url), nil
	}
	if u.Protocol != "http:" && u.Protocol != "https:" {
		return errorResult(url, "Only http and https URLs can be fetched (got "+u.Protocol+")."), nil
	}
	return nil, nil
}

// plainFileURL: a file: URL with no host to parse (file:///…, file:/…,
// file:…), printable ASCII and no backslash, which new URL always takes.
func plainFileURL(url string) (string, bool) {
	if len(url) < 5 || !strings.EqualFold(url[:5], "file:") {
		return "", false
	}
	for i := 0; i < len(url); i++ {
		if url[i] <= 0x20 || url[i] >= 0x7F || url[i] == '\\' {
			return "", false
		}
	}
	rest := url[5:]
	if strings.HasPrefix(rest, "//") && !strings.HasPrefix(rest, "///") {
		return "", false
	}
	return "file:", true
}

// Headless is fetchUrlsHeadless: each URL in the app's hidden web views,
// else over HTTP, at most three at once, results in order.
func Headless(ctx context.Context, urls []any, o Options, host Host, httpFn HTTPFunc) ([]any, error) {
	list := make([]string, len(urls))
	out := make([]any, len(urls))
	todo := make([]int, 0, len(urls))
	for i, raw := range urls {
		s, ok := raw.(string)
		if !ok {
			return nil, httpx.ErrDefer // String(raw) of a non-string: not modelled
		}
		list[i] = jsonx.TrimJS(s)
		res, err := urlCheck(list[i])
		if err != nil {
			return nil, err
		}
		if res != nil {
			out[i] = res
		} else {
			todo = append(todo, i)
		}
	}
	env := o.Env
	if env == "" && host != nil && host.Connected() {
		e, err := BoundEnv(host.Targets(), o.WorkspaceID)
		if err != nil {
			return nil, err
		}
		env = e
	}
	one := func(url string) (*jsonx.Object, error) {
		if host != nil && host.Connected() {
			status, body := host.Request(ctx, "scrape", HostRequest(url, o, env))
			res, fallback, err := ResultFromHost(url, status, body, o.HTML)
			if err != nil {
				return nil, err
			}
			if !fallback {
				return res, nil
			}
		}
		ho := o
		ho.Env = env
		return httpFn(ctx, url, ho)
	}
	var (
		mu    sync.Mutex
		next  int
		first error
		wg    sync.WaitGroup
	)
	workers := min(parallel, len(todo))
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				mu.Lock()
				if next >= len(todo) || first != nil {
					mu.Unlock()
					return
				}
				i := todo[next]
				next++
				mu.Unlock()
				res, err := one(list[i])
				mu.Lock()
				if err != nil {
					if first == nil {
						first = err
					}
				} else {
					out[i] = res
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if first != nil {
		return nil, first
	}
	return out, nil
}
