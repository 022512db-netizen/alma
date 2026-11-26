package app

import (
	"testing"

	"github.com/egoist/mygo"
)

func TestBrScrapeSafariUA(t *testing.T) {
	wk := "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko)"
	if got := brScrapeSafariUA(wk); got != wk+" Version/26.0 Safari/605.1.15" {
		t.Fatalf("WKWebView UA: %q", got)
	}
	for _, ua := range []string{wk + " Version/26.0 Safari/605.1.15", "Mozilla/5.0 (X11) Gecko/20100101 Firefox/140.0", ""} {
		if got := brScrapeSafariUA(ua); got != "" {
			t.Fatalf("%q -> %q", ua, got)
		}
	}
}

func TestBrIabScrapeNeedsHTTPAndScripts(t *testing.T) {
	a := &App{}
	for _, body := range []map[string]any{
		{"url": "file:///etc/passwd", "ready": "true", "extract": "1"},
		{"url": "javascript:alert(1)", "ready": "true", "extract": "1"},
		{"url": "data:text/html,x", "ready": "true", "extract": "1"},
		{"url": "www.google.com/search?q=x", "ready": "true", "extract": "1"},
		{"url": "https://www.google.com/search?q=x", "extract": "1"},
		{"url": "https://www.google.com/search?q=x", "ready": "true"},
	} {
		if status, _ := a.brIabScrape(body); status != 400 {
			t.Fatalf("%v: status %d", body, status)
		}
	}
}

// `alma iab fetch` reads http:// pages too; an app with no window answers
// "no web view" (the server then fetches over HTTP), not 400.
func TestBrIabScrapeTakesHTTP(t *testing.T) {
	a := &App{}
	for _, u := range []string{"http://example.com/", "HTTPS://example.com/", "https://example.com/"} {
		status, out := a.brIabScrape(map[string]any{"url": u, "ready": "true", "extract": "1"})
		m, _ := out.(map[string]any)
		if status != 200 || m["success"] != false || m["error"] != "No web view is available." {
			t.Fatalf("%s: %d %v", u, status, out)
		}
	}
}

func TestBrScrapeLoadError(t *testing.T) {
	if got := brScrapeLoadError(&mygo.LoadError{URL: "http://127.0.0.1:1/", Code: -1004, Description: " Could not connect to the server. "}); got != "The page failed to load: Could not connect to the server." {
		t.Fatalf("got %q", got)
	}
	for _, e := range []*mygo.LoadError{nil, {Code: 7}} {
		if got := brScrapeLoadError(e); got != "The page failed to load." {
			t.Fatalf("%v: got %q", e, got)
		}
	}
}
