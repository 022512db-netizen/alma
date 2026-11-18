package app

import "testing"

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

func TestBrIabScrapeNeedsHTTPSAndScripts(t *testing.T) {
	a := &App{}
	for _, body := range []map[string]any{
		{"url": "http://www.google.com/search?q=x", "ready": "true", "extract": "1"},
		{"url": "https://www.google.com/search?q=x", "extract": "1"},
		{"url": "https://www.google.com/search?q=x", "ready": "true"},
	} {
		if status, _ := a.brIabScrape(body); status != 400 {
			t.Fatalf("%v: status %d", body, status)
		}
	}
}
