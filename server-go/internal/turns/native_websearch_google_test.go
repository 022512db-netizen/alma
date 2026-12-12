package turns

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/providers"
)

func TestGoogleScrapeBody(t *testing.T) {
	b := googleScrapeBody("S16冠军是谁 a&b", "")
	if got := b.Val("url"); got != "https://www.google.com/search?q=S16%E5%86%A0%E5%86%9B%E6%98%AF%E8%B0%81+a%26b" {
		t.Fatalf("url = %v", got)
	}
	if got := b.Val("ready"); got != `document.readyState !== 'loading' && !!document.querySelector("#search .MjjYud, #search h3, #rso h3, div.g h3")` {
		t.Fatalf("ready = %v", got)
	}
	if bl, _ := b.Val("blocked").(string); !strings.Contains(bl, "consent.") || !strings.Contains(bl, "/sorry") {
		t.Fatalf("blocked = %s", bl)
	}
	if ex, _ := b.Val("extract").(string); !strings.Contains(ex, "MjjYud") || !strings.Contains(ex, "/goto") {
		t.Fatalf("extract = %.80s", ex)
	}
}

func TestIsGoogleGotoURL(t *testing.T) {
	for u, want := range map[string]bool{
		"https://www.google.com/goto?url=x":   true,
		"https://www.google.co.jp/goto?url=x": true,
		"https://google.com/goto?url=x":       true,
		"https://www.google.com/url?q=x":      false,
		"https://example.com/goto?url=x":      false,
	} {
		if got := isGoogleGotoURL(u); got != want {
			t.Errorf("%s: %v", u, got)
		}
	}
}

// TestGoogleViaHost: Settings' Google reads the page in the app's web view
// and resolves /goto links; an app that cannot falls through to HTTP.
func TestGoogleViaHost(t *testing.T) {
	goto_ := func(tok string) string { return "https://www.google.com/goto?url=" + tok }
	reply := iabObj(`{"success":true,"value":[
		{"title":"S16 Worlds - Liquipedia","url":"` + goto_("a") + `","snippet":"S16 Worlds champion"},
		{"title":"S16 final recap","url":"https://news.example/s16-final"},
		{"title":"Broken S16","url":"` + goto_("b") + `"},
		{"title":"S16 map","url":"https://maps.google.com/x"}]}`)
	host := &fakeIAB{connected: true, reply: func(op string, _ *jsonx.Object) (int, any) {
		if op != "scrape" {
			t.Fatalf("op %s", op)
		}
		return 200, reply
	}}
	httpCalls := 0
	ws := &webSearcher{
		engine: "google",
		host:   host,
		redirect: func(_ context.Context, u string) string {
			if strings.HasSuffix(u, "=a") {
				return "https://liquipedia.net/s16"
			}
			return ""
		},
		get: func(context.Context, string, []providers.Header) (*providers.FetchResult, error) {
			httpCalls++
			return nil, &nativeToolError{Msg: "no"}
		},
	}
	got, err := ws.collectSerp(context.Background(), "S16 champion")
	if err != nil {
		t.Fatal(err)
	}
	var urls []string
	for _, r := range got {
		urls = append(urls, r.url)
	}
	// Google answers most /goto links past the first few with a "Verifying
	// your request" page: the result stays, with its /goto link.
	if strings.Join(urls, " ") != "https://liquipedia.net/s16 https://news.example/s16-final "+goto_("b") || httpCalls != 0 {
		t.Fatalf("urls = %v, http calls %d", urls, httpCalls)
	}
	if got[0].snippet == nil || *got[0].snippet != "S16 Worlds champion" {
		t.Fatalf("snippet = %v", got[0].snippet)
	}
	// and is not visited: that would only read the verification page.
	o, err := ws.visit(context.Background(), "s16", got[2])
	if err != nil || httpCalls != 0 {
		t.Fatalf("visit of an unresolved /goto: err %v, http calls %d", err, httpCalls)
	}
	if v, _ := o.Get("url"); v != goto_("b") {
		t.Fatalf("visit url = %v", v)
	}

	// A captcha, an app without the op, another engine: HTTP engines run.
	for name, ws := range map[string]*webSearcher{
		"captcha": {engine: "google", host: &fakeIAB{connected: true, reply: func(string, *jsonx.Object) (int, any) {
			return 200, iabObj(`{"success":false,"blocked":true,"error":"captcha"}`)
		}}},
		"old app": {engine: "google", host: &fakeIAB{connected: true, reply: func(string, *jsonx.Object) (int, any) {
			return 404, iabObj(`{"error":"Unknown operation"}`)
		}}},
		"other engine": {engine: "xiaohongshu", host: host},
		"disconnected": {engine: "google", host: &fakeIAB{}},
		"no host":      {engine: "google"},
	} {
		if r := ws.googleViaHost(context.Background(), "S16"); r != nil {
			t.Errorf("%s: %v", name, r)
		}
	}
}

func TestGoogleRedirectTarget(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Header.Get("Referer") != "https://www.google.com/" {
			w.WriteHeader(400)
			return
		}
		if r.URL.Path == "/goto" {
			http.Redirect(w, r, "https://liquipedia.net/s16", http.StatusFound)
			return
		}
		w.WriteHeader(200)
	}))
	defer srv.Close()
	resolve := googleRedirectTarget(func() *sql.DB { return nil }, "UA", "")
	if got := resolve(context.Background(), srv.URL+"/goto?url=x"); got != "https://liquipedia.net/s16" {
		t.Fatalf("got %q", got)
	}
	if got := resolve(context.Background(), srv.URL+"/other"); got != "" {
		t.Fatalf("non-redirect: %q", got)
	}
	if hits.Load() != 2 {
		t.Fatalf("hits %d (the redirect must not be followed)", hits.Load())
	}
}

func TestGoogleScrapeBodyProxy(t *testing.T) {
	if b := googleScrapeBody("q", ""); b.Has("proxy") {
		t.Fatal("no proxy set, yet the scrape names one")
	}
	if b := googleScrapeBody("q", "not a proxy://"); b.Has("proxy") {
		t.Fatal("an unreadable proxy reached the scrape")
	}
	px, _ := jsonx.AsObject(googleScrapeBody("q", "socks5://u:p@127.0.0.1:1080").Val("proxy"))
	if px == nil || px.Val("scheme") != "socks5" || px.Val("host") != "127.0.0.1" || px.Val("port") != float64(1080) || px.Val("username") != "u" || px.Val("password") != "p" {
		t.Fatalf("proxy = %v", px)
	}
}
