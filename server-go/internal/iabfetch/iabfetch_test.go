package iabfetch

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/net/html"

	"github.com/yetone/alma/server-go/internal/htmlmd"
	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// fakeHost is an in-test in-app browser host: nothing reaches the app.
type fakeHost struct {
	mu        sync.Mutex
	connected bool
	targets   []any
	reply     func(op string, body *jsonx.Object) (int, any)
	calls     []*jsonx.Object
}

func (h *fakeHost) Connected() bool { return h.connected }
func (h *fakeHost) Targets() []any  { return h.targets }
func (h *fakeHost) Request(_ context.Context, op string, body any) (int, any) {
	b := body.(*jsonx.Object)
	h.mu.Lock()
	h.calls = append(h.calls, b)
	h.mu.Unlock()
	return h.reply(op, b)
}

func obj(kv ...any) *jsonx.Object {
	o := jsonx.NewObject()
	for i := 0; i < len(kv); i += 2 {
		o.Set(kv[i].(string), kv[i+1])
	}
	return o
}

func scraped(url, title, text string) (int, any) {
	return 200, obj("success", true, "value", obj("url", url, "title", title, "text", text), "url", url)
}

func js(v any) string { return string(jsonx.Marshal(v)) }

func TestG203HostRequest(t *testing.T) {
	req := HostRequest("https://example.com/", Options{}, "")
	if got := strings.Join(req.Keys(), ","); got != "url,ready,extract,timeoutMs" {
		t.Fatal(got)
	}
	if req.Val("ready") != ReadyJS || req.Val("timeoutMs") != float64(30_000) {
		t.Fatal(js(req))
	}
	ex := req.Val("extract").(string)
	for _, want := range []string{"location.href", "document.title", "innerText.slice(0, 40000)"} {
		if !strings.Contains(ex, want) {
			t.Fatalf("extract lacks %q: %s", want, ex)
		}
	}
	if strings.Contains(ex, "outerHTML") || strings.Contains(ex, "setTimeout") {
		t.Fatal(ex)
	}
	if want := "(async () => { return { url: location.href, title: document.title, text: document.body ? document.body.innerText.slice(0, 40000) : '' }; })()"; ex != want {
		t.Fatalf("extract = %s", ex)
	}

	req = HostRequest("http://a.test/", Options{HTML: true, WaitMs: 1500.0, TimeoutMs: 120_000.0}, "Work")
	ex = req.Val("extract").(string)
	if req.Val("env") != "Work" || req.Val("timeoutMs") != float64(45_000) ||
		!strings.Contains(ex, "outerHTML.slice(0, 200000)") || !strings.Contains(ex, "setTimeout(r, 1500)") {
		t.Fatal(js(req))
	}
	for _, c := range []struct {
		in   any
		want float64
	}{{5000.0, 5000}, {-1.0, 30_000}, {"5000", 30_000}, {0.0, 30_000}, {1.5, 2}, {nil, 30_000}} {
		if got := HostRequest("http://a.test/", Options{TimeoutMs: c.in}, "").Val("timeoutMs"); got != c.want {
			t.Fatalf("timeoutMs %v: %v", c.in, got)
		}
	}
	if ex := ExtractJS(false, 90_000.0); !strings.Contains(ex, "setTimeout(r, 45000)") {
		t.Fatal(ex)
	}
}

func TestG203ResultFromHost(t *testing.T) {
	st, b := scraped("https://a.test/b", "A", "hello")
	b.(*jsonx.Object).Val("value").(*jsonx.Object).Set("html", "<p>")
	res, fb, err := ResultFromHost("https://a.test", st, b, false)
	if err != nil || fb || js(res) != `{"url":"https://a.test","finalUrl":"https://a.test/b","title":"A","text":"hello"}` {
		t.Fatal(js(res), fb, err)
	}
	res, _, _ = ResultFromHost("https://a.test", st, b, true)
	if res.Val("html") != "<p>" {
		t.Fatal(js(res))
	}
	res, fb, _ = ResultFromHost("https://a.test", 200, obj("success", false, "error", "The page failed to load: not found"), false)
	if fb || js(res) != `{"url":"https://a.test","error":"The page failed to load: not found"}` {
		t.Fatal(js(res))
	}
	res, _, _ = ResultFromHost("https://a.test", 504, obj("error", "The page did not load in time."), false)
	if js(res) != `{"url":"https://a.test","error":"The page did not load in time."}` {
		t.Fatal(js(res))
	}
	res, _, _ = ResultFromHost("https://a.test", 504, obj(), false)
	if res.Val("error") != "The page did not load in time." {
		t.Fatal(js(res))
	}
	res, _, _ = ResultFromHost("https://a.test", 200, obj("success", false), false)
	if res.Val("error") != "The page failed to load." {
		t.Fatal(js(res))
	}
	// The app cannot fetch at all: HTTP's turn.
	for _, c := range []struct {
		status int
		body   any
	}{
		{200, obj("success", false, "error", "No web view is available.")},
		{503, obj("error", "No in-app browser is connected.")},
		{400, obj("error", "scrape needs an https url, ready and extract")},
		{501, obj("error", "No in-app browser op scrape")},
	} {
		if res, fb, err := ResultFromHost("https://a.test", c.status, c.body, false); !fb || res != nil || err != nil {
			t.Fatalf("%d %s: %v %v", c.status, js(c.body), js(res), err)
		}
	}
	// Final URL falls back to the body's url, then the asked one.
	res, _, _ = ResultFromHost("https://a.test", 200, obj("success", true, "value", obj("title", "T")), false)
	if js(res) != `{"url":"https://a.test","finalUrl":"https://a.test","title":"T","text":""}` {
		t.Fatal(js(res))
	}
	res, _, _ = ResultFromHost("https://a.test", 200, obj("success", true, "url", "https://a.test/z", "value", obj()), false)
	if res.Val("finalUrl") != "https://a.test/z" {
		t.Fatal(js(res))
	}
	// Text is cut at 40000 UTF-16 units.
	res, _, _ = ResultFromHost("https://a.test", 200, obj("success", true, "value", obj("text", strings.Repeat("x", 50_000))), false)
	if len(res.Val("text").(string)) != TextMax {
		t.Fatal(len(res.Val("text").(string)))
	}
	if _, _, err := ResultFromHost("https://a.test", 200, obj("success", true, "value", obj("text", strings.Repeat("x", TextMax-1)+"😀")), false); !errors.Is(err, httpx.ErrDefer) {
		t.Fatal(err)
	}
}

func noHTTP(context.Context, string, Options) (*jsonx.Object, error) {
	return nil, errors.New("no http")
}

func TestG203HeadlessInOrderThreeAtOnce(t *testing.T) {
	var mu sync.Mutex
	live, peak := 0, 0
	h := &fakeHost{connected: true}
	h.reply = func(op string, b *jsonx.Object) (int, any) {
		if op != "scrape" {
			panic(op)
		}
		mu.Lock()
		live++
		peak = max(peak, live)
		mu.Unlock()
		url := b.Val("url").(string)
		if strings.HasSuffix(url, "/0") {
			time.Sleep(30 * time.Millisecond)
		} else {
			time.Sleep(5 * time.Millisecond)
		}
		mu.Lock()
		live--
		mu.Unlock()
		return scraped(url, "T "+url, "x")
	}
	var urls []any
	for i := range 7 {
		urls = append(urls, "https://e.test/"+string(rune('0'+i)))
	}
	out, err := Headless(context.Background(), urls, Options{}, h, noHTTP)
	if err != nil {
		t.Fatal(err)
	}
	for i, r := range out {
		o := r.(*jsonx.Object)
		if o.Val("url") != urls[i] || o.Val("title") != "T "+urls[i].(string) {
			t.Fatalf("%d: %s", i, js(o))
		}
	}
	for _, c := range h.calls {
		if c.Val("ready") != ReadyJS {
			t.Fatal(js(c))
		}
	}
	if peak != 3 {
		t.Fatalf("peak = %d", peak)
	}
}

func TestG203BoundEnv(t *testing.T) {
	targets := []any{
		obj("workspaceId", "w1", "url", "https://x", "title", "", "env", "work"),
		obj("workspaceId", "w2", "url", "https://y", "title", "", "env", ""),
	}
	h := &fakeHost{connected: true, targets: targets}
	h.reply = func(_ string, b *jsonx.Object) (int, any) { return scraped(b.Val("url").(string), "", "") }
	ctx := context.Background()
	for _, o := range []Options{{WorkspaceID: "w1"}, {WorkspaceID: "w2"}, {WorkspaceID: "w1", Env: "Personal"}} {
		if _, err := Headless(ctx, []any{"https://e.test/"}, o, h, noHTTP); err != nil {
			t.Fatal(err)
		}
	}
	var envs []string
	for _, c := range h.calls {
		e, has := c.Get("env")
		if !has {
			envs = append(envs, "<none>")
		} else {
			envs = append(envs, e.(string))
		}
	}
	if strings.Join(envs, ",") != "work,<none>,Personal" {
		t.Fatal(envs)
	}
	if e, _ := BoundEnv(targets[:1], nil); e != "work" {
		t.Fatal(e)
	}
	if e, _ := BoundEnv(targets, nil); e != "" {
		t.Fatal(e)
	}
	if _, err := BoundEnv(targets, 7.0); !errors.Is(err, httpx.ErrDefer) {
		t.Fatal(err)
	}
	if _, err := BoundEnv([]any{obj("env", 3.0)}, nil); !errors.Is(err, httpx.ErrDefer) {
		t.Fatal(err)
	}
}

func TestG203HeadlessFallsBackToHTTP(t *testing.T) {
	ctx := context.Background()
	var httpCalls []Options
	httpFn := func(_ context.Context, url string, o Options) (*jsonx.Object, error) {
		httpCalls = append(httpCalls, o)
		return obj("url", url, "finalUrl", url, "title", "over http", "text", "t"), nil
	}
	none := &fakeHost{reply: func(string, *jsonx.Object) (int, any) { panic("not connected") }}
	out, err := Headless(ctx, []any{"https://e.test/"}, Options{}, none, httpFn)
	if err != nil || js(out) != `[{"url":"https://e.test/","finalUrl":"https://e.test/","title":"over http","text":"t"}]` {
		t.Fatal(js(out), err)
	}
	if out, _ := Headless(ctx, []any{"https://e.test/"}, Options{}, nil, httpFn); len(out) != 1 {
		t.Fatal(js(out))
	}

	noView := &fakeHost{connected: true, targets: []any{obj("env", "work")}, reply: func(string, *jsonx.Object) (int, any) {
		return 200, obj("success", false, "error", "No web view is available.")
	}}
	httpCalls = nil
	out, _ = Headless(ctx, []any{"https://e.test/"}, Options{}, noView, httpFn)
	if out[0].(*jsonx.Object).Val("title") != "over http" || len(noView.calls) != 1 {
		t.Fatal(js(out))
	}
	// HTTP gets the environment the tab is in.
	if len(httpCalls) != 1 || httpCalls[0].Env != "work" {
		t.Fatal(httpCalls)
	}

	failed := &fakeHost{connected: true, reply: func(string, *jsonx.Object) (int, any) {
		return 200, obj("success", false, "error", "The page failed to load: refused")
	}}
	httpCalls = nil
	out, _ = Headless(ctx, []any{"https://e.test/"}, Options{}, failed, httpFn)
	if js(out) != `[{"url":"https://e.test/","error":"The page failed to load: refused"}]` || len(httpCalls) != 0 {
		t.Fatal(js(out), httpCalls)
	}
}

func TestG203HeadlessBadURLs(t *testing.T) {
	h := &fakeHost{connected: true}
	h.reply = func(_ string, b *jsonx.Object) (int, any) { return scraped(b.Val("url").(string), "ok", "") }
	out, err := Headless(context.Background(), []any{"not a url", "file:///etc/passwd", " https://e.test/ ", "file:x"}, Options{}, h, noHTTP)
	if err != nil {
		t.Fatal(err)
	}
	if js(out[0]) != `{"url":"not a url","error":"Invalid URL: not a url"}` {
		t.Fatal(js(out[0]))
	}
	if js(out[1]) != `{"url":"file:///etc/passwd","error":"Only http and https URLs can be fetched (got file:)."}` {
		t.Fatal(js(out[1]))
	}
	if o := out[2].(*jsonx.Object); o.Val("title") != "ok" || o.Val("url") != "https://e.test/" {
		t.Fatal(js(o))
	}
	if out[3].(*jsonx.Object).Val("error") != "Only http and https URLs can be fetched (got file:)." {
		t.Fatal(js(out[3]))
	}
	if len(h.calls) != 1 {
		t.Fatal(len(h.calls))
	}
	// Nothing is asked of the app before a URL Go cannot read defers.
	h.calls = nil
	for _, u := range []any{3.0, "ftp://e.test/x", "file://host/x"} {
		if _, err := Headless(context.Background(), []any{"https://e.test/", u}, Options{}, h, noHTTP); !errors.Is(err, httpx.ErrDefer) || len(h.calls) != 0 {
			t.Fatal(u, err, len(h.calls))
		}
	}
}

// fakeFetch answers each request with the next response, recording what
// was asked.
type fakeFetch struct {
	res   []*Response
	errs  []error
	calls []struct {
		url     string
		headers []Header
	}
	cookie     string
	cookieURLs []string
}

func (f *fakeFetch) deps() HTTPDeps {
	return HTTPDeps{
		Fetch: func(ctx context.Context, url string, headers []Header) (*Response, error) {
			f.calls = append(f.calls, struct {
				url     string
				headers []Header
			}{url, headers})
			i := len(f.calls) - 1
			if i < len(f.errs) && f.errs[i] != nil {
				if f.errs[i] == context.DeadlineExceeded {
					<-ctx.Done()
					return nil, ctx.Err()
				}
				return nil, f.errs[i]
			}
			return f.res[i], nil
		},
		CookieFor: func(url string) (string, error) {
			f.cookieURLs = append(f.cookieURLs, url)
			return f.cookie, nil
		},
	}
}

func page(body string, finalURL, contentType string, status int) *Response {
	h := http.Header{}
	if contentType != "" {
		h.Set("Content-Type", contentType)
	}
	return &Response{Status: status, Header: h, Body: []byte(body), FinalURL: finalURL}
}

func header(hs []Header, name string) (string, bool) {
	for _, h := range hs {
		if h.Name == name {
			return h.Value, true
		}
	}
	return "", false
}

const exampleHTML = `<!doctype html><html><head><title> Example Domain </title><style>p{color:red}</style><script>var x = 1</script></head>
<body><div><h1>Example   Domain</h1><p>This domain is for use in <a href="/x">documentation</a> examples.</p>
<p hidden>secret</p><div style="display: none">gone</div><noscript>enable js</noscript>
<ul><li>one</li><li>two</li></ul><table><tr><td>a</td><td>b</td></tr></table><pre>  keep
   this</pre>line<br>break</div></body></html>`

func TestG203OverHTTPReadsThePage(t *testing.T) {
	f := &fakeFetch{cookie: "sid=jar", res: []*Response{page(exampleHTML, "https://example.com/final", "text/html; charset=utf-8", 200)}}
	r, err := OverHTTP(context.Background(), "https://example.com/", Options{HTML: true}, f.deps())
	if err != nil {
		t.Fatal(err)
	}
	if r.Val("finalUrl") != "https://example.com/final" || r.Val("title") != "Example Domain" {
		t.Fatal(js(r))
	}
	if want := "Example Domain\n\nThis domain is for use in documentation examples.\n\none\ntwo\na\tb\n  keep\n   this\nline\nbreak"; r.Val("text") != want {
		t.Fatalf("text = %q", r.Val("text"))
	}
	if !strings.Contains(r.Val("html").(string), "<title> Example Domain </title>") {
		t.Fatal(r.Val("html"))
	}
	if got := strings.Join(r.Keys(), ","); got != "url,finalUrl,title,text,html" {
		t.Fatal(got)
	}
	c := f.calls[0]
	if c.url != "https://example.com/" {
		t.Fatal(c.url)
	}
	var names []string
	for _, h := range c.headers {
		names = append(names, h.Name)
	}
	if strings.Join(names, ",") != "User-Agent,Accept,Accept-Language,Cookie" {
		t.Fatal(names)
	}
	if ua, _ := header(c.headers, "User-Agent"); ua != ToolBrowserUserAgent {
		t.Fatal(ua)
	}
	if ck, _ := header(c.headers, "Cookie"); ck != "sid=jar" {
		t.Fatal(ck)
	}
}

func TestG203OverHTTPCookieOnlyInTheDefaultEnv(t *testing.T) {
	for _, c := range []struct {
		env  string
		want bool
	}{{"", true}, {" Default ", true}, {"Work", false}} {
		f := &fakeFetch{cookie: "sid=jar", res: []*Response{page("<p>x</p>", "", "text/html", 200)}}
		if _, err := OverHTTP(context.Background(), "https://e.test/", Options{Env: c.env}, f.deps()); err != nil {
			t.Fatal(err)
		}
		if _, has := header(f.calls[0].headers, "Cookie"); has != c.want || (len(f.cookieURLs) == 1) != c.want {
			t.Fatalf("env %q: cookie %v", c.env, has)
		}
	}
	// No cookie in the jar: no header.
	f := &fakeFetch{res: []*Response{page("<p>x</p>", "", "text/html", 200)}}
	OverHTTP(context.Background(), "https://e.test/", Options{}, f.deps())
	if _, has := header(f.calls[0].headers, "Cookie"); has {
		t.Fatal("cookie sent")
	}
}

func TestG203OverHTTPCharset(t *testing.T) {
	gbk := []byte{0x3c, 0x6d, 0x65, 0x74, 0x61, 0x20, 0x63, 0x68, 0x61, 0x72, 0x73, 0x65, 0x74, 0x3d, 0x67, 0x62, 0x6b, 0x3e, 0x3c, 0x70, 0x3e, 0xc4, 0xe3, 0xba,
		0xc3, 0x3c, 0x2f, 0x70, 0x3e}
	f := &fakeFetch{res: []*Response{
		page(string(gbk), "", "text/html", 200),
		page(string(gbk[21:25]), "", "text/plain; charset=\"GBK\"", 200),
		page("caf\xe9", "", "text/plain; charset=nope", 200),
		page("<p>\xef\xbb\xbfhi</p>", "", "text/html", 200),
		page("x", "", "text/plain; charset=utf-16le", 200),
	}}
	ctx := context.Background()
	for i, want := range []string{"你好", "你好", "caf�", "hi"} {
		r, err := OverHTTP(ctx, "https://e.test/", Options{}, f.deps())
		if err != nil || r.Val("text") != want {
			t.Fatalf("%d: %v %v", i, js(r), err)
		}
	}
	if _, err := OverHTTP(ctx, "https://e.test/", Options{}, f.deps()); !errors.Is(err, httpx.ErrDefer) {
		t.Fatal("utf-16:", err)
	}
	if got := charsetOf("", []byte("<meta\xa0charset=\xa0windows-1251>")); got != "windows-1251" {
		t.Fatal(got)
	}
	if got := charsetOf("text/html;Charset = 'shift_jis'", nil); got != "shift_jis" {
		t.Fatal(got)
	}
	if got := charsetOf("text/html", []byte(strings.Repeat(" ", 4096)+"<meta charset=gbk>")); got != "utf-8" {
		t.Fatal(got)
	}
}

func TestG203OverHTTPTextJSONAndBinaries(t *testing.T) {
	f := &fakeFetch{res: []*Response{
		page(`{"a":1}`, "", "application/json", 200),
		page("\x01\x02\x03", "", "image/png", 200),
		page("<title>Not Found</title><h1>404</h1>", "", "text/html", 404),
		page("<title>x</title>hi", "https://e.test/b#frag", "", 200),
	}}
	ctx := context.Background()
	r, _ := OverHTTP(ctx, "https://e.test/a.json", Options{}, f.deps())
	if js(r) != `{"url":"https://e.test/a.json","finalUrl":"https://e.test/a.json","title":"","text":"{\"a\":1}"}` {
		t.Fatal(js(r))
	}
	r, _ = OverHTTP(ctx, "https://e.test/a.png", Options{}, f.deps())
	if js(r) != `{"url":"https://e.test/a.png","error":"Not a page with text (image/png)."}` {
		t.Fatal(js(r))
	}
	r, _ = OverHTTP(ctx, "https://e.test/x", Options{}, f.deps())
	if r.Val("title") != "Not Found" || r.Val("text") != "404" {
		t.Fatal(js(r))
	}
	// No content type reads as HTML; response.url has no fragment.
	r, _ = OverHTTP(ctx, "https://E.test/a#top", Options{}, f.deps())
	if r.Val("finalUrl") != "https://e.test/b" || r.Val("title") != "x" || r.Val("text") != "hi" {
		t.Fatal(js(r))
	}
	f = &fakeFetch{res: []*Response{page("hi", "", "", 200)}}
	r, _ = OverHTTP(ctx, "https://E.test/a#top", Options{}, f.deps())
	if r.Val("finalUrl") != "https://e.test/a" {
		t.Fatal(js(r))
	}
}

func TestG203OverHTTPFailures(t *testing.T) {
	ctx := context.Background()
	f := &fakeFetch{errs: []error{&FetchError{Msg: "fetch failed: connect ECONNREFUSED 127.0.0.1:1"}}}
	r, err := OverHTTP(ctx, "http://127.0.0.1:1/", Options{}, f.deps())
	if err != nil || js(r) != `{"url":"http://127.0.0.1:1/","error":"fetch failed: connect ECONNREFUSED 127.0.0.1:1"}` {
		t.Fatal(js(r), err)
	}
	f = &fakeFetch{errs: []error{context.DeadlineExceeded}}
	r, err = OverHTTP(ctx, "https://e.test/slow", Options{TimeoutMs: 1000.0}, f.deps())
	if err != nil || js(r) != `{"url":"https://e.test/slow","error":"The page did not load in 1s."}` {
		t.Fatal(js(r), err)
	}
	if timeoutMessage(2000) != "The page did not load in 2s." || timeoutMessage(1500) != "The page did not load in 2s." || timeoutMessage(600_000) != "The page did not load in 600s." {
		t.Fatal(timeoutMessage(1500))
	}
	// Anything else is Node's.
	f = &fakeFetch{errs: []error{httpx.ErrDefer}}
	if _, err := OverHTTP(ctx, "https://e.test/", Options{}, f.deps()); !errors.Is(err, httpx.ErrDefer) {
		t.Fatal(err)
	}
	// The caller gone: no answer at all.
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	f = &fakeFetch{errs: []error{context.Canceled}}
	if _, err := OverHTTP(cctx, "https://e.test/", Options{}, f.deps()); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	// A jar Node would read differently.
	d := (&fakeFetch{}).deps()
	d.CookieFor = func(string) (string, error) { return "", httpx.ErrDefer }
	if _, err := OverHTTP(ctx, "https://e.test/", Options{}, d); !errors.Is(err, httpx.ErrDefer) {
		t.Fatal(err)
	}
	// CDATA in HTML: domino's own.
	f = &fakeFetch{res: []*Response{page("<svg><![CDATA[x]]></svg>", "", "text/html", 200)}}
	if _, err := OverHTTP(ctx, "https://e.test/", Options{}, f.deps()); !errors.Is(err, httpx.ErrDefer) {
		t.Fatal(err)
	}
}

func TestG203VisibleText(t *testing.T) {
	if VisibleText(nil) != "" {
		t.Fatal("nil")
	}
	for _, c := range []struct{ in, want string }{
		{`<p>a</p><p>b</p>`, "a\n\nb"},
		{`<div>a <b>b</b>  c</div>`, "a b c"},
		{`<span>a</span> <span>b</span>`, "a b"},
		{`<div>a</div><div>b</div>`, "a\nb"},
		{`<input type="HIDDEN" value="x"><span>y</span>`, "y"},
		{`<div style="color:red; display:none">x</div>y`, "y"},
		{`<div style="x-display:none">x</div>`, "x"},
		{`<textarea>  a
  b</textarea>`, "a\n  b"},
		{`<table><tr><th>h1</th><th>h2</th></tr><tr><td>1</td><td>2</td></tr></table>`, "h1\th2\n1\t2"},
		{`a<br><br><br><br>b`, "a\n\nb"},
		{`<p>x   </p>   <p>  y</p>`, "x\n\ny"},
		{`<select><option>o</option></select><svg><text>s</text></svg>z`, "z"},
	} {
		doc := parseDoc(c.in)
		if got := VisibleText(doc); got != c.want {
			t.Errorf("%s: %q, want %q", c.in, got, c.want)
		}
	}
}

func TestG203Routes(t *testing.T) {
	h := &fakeHost{connected: true}
	h.reply = func(_ string, b *jsonx.Object) (int, any) { return scraped(b.Val("url").(string), "T", "x") }
	settings := obj("browser", obj("environments", []any{obj("id", "work", "name", "Work")}))
	var httpOpts []Options
	rt := &Routes{
		Host:     h,
		Settings: func(context.Context) (*jsonx.Object, error) { return settings, nil },
		HTTP: func(_ context.Context, url string, o Options) (*jsonx.Object, error) {
			httpOpts = append(httpOpts, o)
			return obj("url", url), nil
		},
	}
	reg := router.New("")
	rt.Register(reg, "iab-host")
	want := func(body string, status int, out string) {
		t.Helper()
		w, err := routetest.Do(t, reg, "POST", "/api/iab/fetch", body)
		if err != nil {
			t.Fatalf("%s: %v", body, err)
		}
		if w.Code != status || strings.TrimSpace(w.Body.String()) != out {
			t.Fatalf("%s: %d %s", body, w.Code, w.Body.String())
		}
	}
	want(`{"url":"https://e.test/"}`, 200, `{"success":true,"value":[{"url":"https://e.test/","finalUrl":"https://e.test/","title":"T","text":"x"}]}`)
	want(`{"urls":["https://e.test/1","nope"]}`, 200, `{"success":true,"value":[{"url":"https://e.test/1","finalUrl":"https://e.test/1","title":"T","text":"x"},{"url":"nope","error":"Invalid URL: nope"}]}`)
	want(`{}`, 200, `{"success":true,"value":[]}`)
	want(``, 200, `{"success":true,"value":[]}`)
	want(`{"url":"https://e.test/","env":"Nope"}`, 400, `{"error":"No browser environment named \"Nope\". Environments: \"default\", \"Work\"."}`)
	want(`{"url":"https://e.test/","env":" work ","html":1,"waitMs":10,"timeoutMs":20}`, 200, `{"success":true,"value":[{"url":"https://e.test/","finalUrl":"https://e.test/","title":"T","text":"x","html":""}]}`)
	last := h.calls[len(h.calls)-1]
	if last.Val("env") != "work" || last.Val("timeoutMs") != float64(20) || !strings.Contains(last.Val("extract").(string), "setTimeout(r, 10)") {
		t.Fatal(js(last))
	}
	// No app: over HTTP, with what was asked.
	h.connected = false
	want(`{"url":"https://e.test/","workspace":"w1","timeoutMs":5}`, 200, `{"success":true,"value":[{"url":"https://e.test/"}]}`)
	if len(httpOpts) != 1 || httpOpts[0].TimeoutMs != float64(5) || httpOpts[0].WorkspaceID != "w1" {
		t.Fatal(httpOpts)
	}
	h.connected = true
	for _, b := range []string{`[1]`, `{"url":["https://e.test/"]}`, `{"urls":[1]}`, `{"url":"https://e.test/","workspace":7}`} {
		if _, err := routetest.Do(t, reg, "POST", "/api/iab/fetch", b); !errors.Is(err, httpx.ErrDefer) {
			t.Fatalf("%s: %v", b, err)
		}
	}
}

func parseDoc(s string) *html.Node {
	doc := htmlmd.Parse(s)
	if b := htmlmd.Body(doc); b != nil {
		return b
	}
	return doc
}

func TestG203Clipboard(t *testing.T) {
	reg := router.New("")
	(&Routes{}).Register(reg, "iab-host")
	for _, c := range []struct{ body, want string }{
		{``, `{"success":true,"value":{"text":"","hasImage":false}}`},
		{`{}`, `{"success":true,"value":{"text":"","hasImage":false}}`},
		{`{"action":"read"}`, `{"success":true,"value":{"text":"","hasImage":false}}`},
		{`{"action":"write","text":"hi"}`, `{"success":true}`},
		{`{"action":"write","imageBase64":"aGk="}`, `{"success":true}`},
		{`{"action":"write","imageBase64":0}`, `{"success":true}`},
	} {
		w, err := routetest.Do(t, reg, "POST", "/api/iab/clipboard", c.body)
		if err != nil || w.Code != 200 || strings.TrimSpace(w.Body.String()) != c.want {
			t.Fatalf("%s: %v %d %s", c.body, err, w.Code, w.Body.String())
		}
	}
	for _, b := range []string{`{"action":"write","imageBase64":{}}`, `{"action":"write","imageBase64":1}`, `"x"`} {
		if _, err := routetest.Do(t, reg, "POST", "/api/iab/clipboard", b); !errors.Is(err, httpx.ErrDefer) {
			t.Fatalf("%s: %v", b, err)
		}
	}
}

func TestG203RoutesSettingsFail(t *testing.T) {
	reg := router.New("")
	(&Routes{Settings: func(context.Context) (*jsonx.Object, error) { return nil, errors.New("db") }}).Register(reg, "iab-host")
	if _, err := routetest.Do(t, reg, "POST", "/api/iab/fetch", `{"url":"https://e.test/","env":"x"}`); !errors.Is(err, httpx.ErrDefer) {
		t.Fatal(err)
	}
}
