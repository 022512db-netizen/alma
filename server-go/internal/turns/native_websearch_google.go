package turns

// Google for a WebSearch in the native desktop app's server (webSearch.ts
// collectGoogleViaNativeHost). The server is headless and Google answers
// plain HTTP with a page that needs JavaScript, so the native app reads the
// result page in a hidden web view of its own (the "scrape" host op,
// desktop-native br_iab_scrape.go), as Electron does in its off-screen
// window. Its result links are opaque /goto redirects that Google resolves
// for a request coming from its own pages (a Referer), without following.
//
// Anything short of results (no host, an app without the op, a captcha, a
// timeout) returns nil and the search goes on over HTTP as before.

import (
	"context"
	"database/sql"
	_ "embed"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/jsurl"
	"github.com/yetone/alma/server-go/internal/providers"
)

//go:embed google_serp.js
var googleSerpExtractJS string

const (
	googleResultWaitSelector = "#search .MjjYud, #search h3, #rso h3, div.g h3"
	// A captcha (/sorry), or the EU's consent page: neither has results,
	// and waiting would only end in the timeout.
	googleBlockedJS       = `location.hostname.indexOf('consent.') === 0 || location.pathname.indexOf('/sorry') === 0 || !!document.querySelector('form#captcha-form, iframe[src*="recaptcha"]')`
	googleScrapeTimeoutMs = 20_000
	googleRedirectTimeout = 5 * time.Second
)

// googleScrapeBody is the "scrape" request for query (webSearch.ts googleScrapeRequest).
// proxy is Settings → Web Search's own (webSearchProxy); "" for none.
func googleScrapeBody(query, proxy string) *jsonx.Object {
	o := jsonx.NewObject()
	o.Set("url", "https://www.google.com/search?q="+googleQueryEscape(query))
	// The whole page is parsed: the results arrive in its HTML, and the
	// first one can be in the DOM before the rest.
	o.Set("ready", "document.readyState !== 'loading' && !!document.querySelector("+jsonx.MarshalString(googleResultWaitSelector)+")")
	o.Set("blocked", googleBlockedJS)
	o.Set("extract", googleSerpExtractJS)
	o.Set("timeoutMs", float64(googleScrapeTimeoutMs))
	if px := webScrapeProxy(proxy); px != nil {
		o.Set("proxy", px)
	}
	return o
}

// googleQueryEscape is URLSearchParams' encoding of q (space as +).
func googleQueryEscape(q string) string {
	var b strings.Builder
	for i := 0; i < len(q); i++ {
		c := q[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', strings.IndexByte("*-._", c) >= 0:
			b.WriteByte(c)
		case c == ' ':
			b.WriteByte('+')
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

// isGoogleGotoURL is webSearch.ts isGoogleGotoUrl.
func isGoogleGotoURL(raw string) bool {
	u, ok, sure := jsurl.Parse(raw)
	if !sure || !ok {
		return false
	}
	h := strings.ToLower(u.Hostname)
	return (h == "google.com" || strings.HasPrefix(h, "google.") || strings.Contains(h, ".google.")) && u.Pathname == "/goto"
}

// isGoogleHost is a hostname of Google's own (the extractor's isGoogleInternalUrl).
func isGoogleHost(host string) bool {
	h := strings.ToLower(host)
	return strings.Contains(h, "google.com") || strings.Contains(h, "google.co.") || strings.Contains(h, "gstatic.com")
}

// googleViaHost asks the app's web view for Google's results; nil when
// there are none to give.
func (ws *webSearcher) googleViaHost(ctx context.Context, query string) []serpResult {
	if ws.engine != "google" && ws.engine != "deepseek" || ws.host == nil || !ws.host.Connected() {
		return nil
	}
	status, body := ws.host.Request(ctx, "scrape", googleScrapeBody(query, ws.proxy))
	o, _ := jsonx.AsObject(body)
	if status != 200 || o == nil || o.Val("success") != true {
		msg, _ := iabErrorOf(o)
		log.Printf("[WebSearch] Google (app web view) gave no results (%d): %s", status, msg)
		return nil
	}
	arr, _ := o.Val("value").([]any)
	var raw []serpResult
	for _, e := range arr {
		m, ok := jsonx.AsObject(e)
		if !ok {
			continue
		}
		r := serpResult{title: iabStr(m.Val("title")), url: iabStr(m.Val("url"))}
		if s := iabStr(m.Val("snippet")); s != "" {
			r.snippet = &s
		}
		raw = append(raw, r)
	}
	results, ok := sanitizeSerpResults(raw)
	if !ok {
		return nil
	}
	results, unresolved := ws.resolveGoogleRedirects(ctx, results)
	log.Printf("[WebSearch] Google (app web view) returned %d results (%d links left as Google's)", len(results), unresolved)
	return results
}

// resolveGoogleRedirects is collectGoogleViaNativeHost's resolution: each
// /goto link becomes where it points. Google lets a few resolve in a row and
// answers the rest with a "Verifying your request" page; such a result keeps
// its /goto link (a click in a browser still gets there) for its title and
// snippet. unresolved counts them.
func (ws *webSearcher) resolveGoogleRedirects(ctx context.Context, in []serpResult) (out []serpResult, unresolved int) {
	resolve := ws.redirect
	out = append([]serpResult(nil), in...)
	if resolve == nil {
		return out, 0
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	for i, r := range out {
		if !isGoogleGotoURL(r.url) {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			target := resolve(ctx, r.url)
			if target == "" || !httpSchemeRe.MatchString(target) || isGoogleGotoURL(target) {
				mu.Lock()
				unresolved++
				mu.Unlock()
				return
			}
			out[i].url = target
		}()
	}
	wg.Wait()
	kept, ok := sanitizeSerpResults(out)
	if !ok {
		return nil, unresolved
	}
	return kept, unresolved
}

// googleRedirectTarget is where a /goto link points, asked as a click on a
// Google page would (a Referer), without following; "" when it does not say.
func googleRedirectTarget(db func() *sql.DB, userAgent, proxy string) func(ctx context.Context, rawURL string) string {
	client := &http.Client{
		Transport:     providers.GlobalTransport{DB: db, Proxy: proxy},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return func(ctx context.Context, rawURL string) string {
		ctx, cancel := context.WithTimeout(ctx, googleRedirectTimeout)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, "GET", rawURL, nil)
		if err != nil {
			return ""
		}
		req.Header.Set("Referer", "https://www.google.com/")
		if userAgent != "" {
			req.Header.Set("User-Agent", userAgent)
		}
		res, err := client.Do(req)
		if err != nil {
			return ""
		}
		res.Body.Close()
		if res.StatusCode < 300 || res.StatusCode >= 400 {
			return ""
		}
		loc, err := res.Location()
		if err != nil {
			return ""
		}
		return loc.String()
	}
}
