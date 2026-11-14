//go:build contract

package contract

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// TestCtSystemB65 covers the /api/system routes (B65). The font list is
// the machine's, so the golden keeps its properties and the log its hash
// (the same in every mode on one machine). Installed apps are unsupported
// on the headless server. Site icons come from a local site: a redirect,
// link tags, a manifest, a raster that the headless nativeImage cannot
// read, an SVG over 100 KB and a favicon that is an SVG by its content.
// Every case finds an SVG, so no request reaches Google's favicon service.
func TestCtSystemB65(t *testing.T) {
	// route: GET /api/system/fonts
	// route: GET /api/system/installed-apps
	// route: GET /api/system/installed-apps/icon
	// route: GET /api/system/site-icon
	c := newClient(t)
	var lines []string
	add := func(name string, r *ctResp) {
		lines = append(lines, name+": "+strconv.Itoa(r.Status)+" "+strings.TrimSpace(string(r.Body)))
	}

	fonts := c.get("/api/system/fonts").Want(200).Obj()["fonts"].([]any)
	quoted, dup, empty := 0, 0, 0
	seen := map[string]bool{}
	h := sha256.New()
	for _, f := range fonts {
		s := f.(string)
		fmt.Fprintln(h, s)
		if s == "" {
			empty++
		}
		if strings.HasPrefix(s, `"`) || strings.HasSuffix(s, `"`) {
			quoted++
		}
		if seen[s] {
			dup++
		}
		seen[s] = true
	}
	t.Logf("fonts: %d, sha256 %s", len(fonts), hex.EncodeToString(h.Sum(nil)))
	lines = append(lines, fmt.Sprintf("fonts: nonempty=%v quoted=%d dup=%d empty=%d", len(fonts) > 0, quoted, dup, empty))

	add("installed-apps", c.get("/api/system/installed-apps"))
	add("icon", c.get("/api/system/installed-apps/icon?path="+url.QueryEscape("/Applications/Safari.app")))
	add("icon no path", c.get("/api/system/installed-apps/icon"))

	svg := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1"><rect width="1" height="1"/></svg>`
	var mu sync.Mutex
	var reqs []string
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		ua := "ua=other"
		if strings.Contains(r.UserAgent(), "Chrome/130.0") {
			ua = "ua=chrome"
		}
		reqs = append(reqs, r.URL.RequestURI()+" "+ua)
		mu.Unlock()
		switch r.URL.Path {
		case "/start":
			http.Redirect(w, r, "/home/", http.StatusFound)
		case "/home/":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, `<html><head><link rel="icon" href="big.png" sizes="512x512">`+
				`<link rel="mask-icon" href="/mask.svg"><LINK REL="Manifest" href="../m.json"></head></html>`)
		case "/m.json":
			fmt.Fprint(w, `{"icons":[{"src":"/icons/padded.svg","purpose":"maskable"},{"src":"icons/a.svg","sizes":"any"}]}`)
		case "/home/big.png", "/two/small.png":
			w.Header().Set("Content-Type", "image/png")
			fmt.Fprint(w, "\x89PNG\r\n\x1a\nnot really")
		case "/icons/a.svg", "/two/ok.svg":
			w.Header().Set("Content-Type", "image/svg+xml")
			fmt.Fprint(w, svg)
		case "/two/":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<link rel=icon type=image/svg+xml href=huge.svg><link rel="apple-touch-icon" href='small.png'>`+
				`<link rel="shortcut icon" href="ok.svg?v=1#x">`)
		case "/two/huge.svg":
			w.Header().Set("Content-Type", "image/svg+xml")
			fmt.Fprint(w, `<svg xmlns="http://www.w3.org/2000/svg">`+strings.Repeat(" ", 100*1024)+`</svg>`)
		case "/favicon.ico":
			w.Header().Set("Content-Type", "image/x-icon")
			fmt.Fprint(w, svg)
		default:
			http.NotFound(w, r)
		}
	}))
	defer site.Close()
	origin := site.URL
	icon := func(name, input string) {
		t.Helper()
		mu.Lock()
		reqs = nil
		mu.Unlock()
		r := c.get("/api/system/site-icon?url=" + url.QueryEscape(input))
		mu.Lock()
		got := append([]string(nil), reqs...)
		mu.Unlock()
		lines = append(lines, name+": "+strconv.Itoa(r.Status)+" "+strings.TrimSpace(string(r.Body)), "  fetched: "+strings.Join(got, ", "))
	}
	icon("site-icon redirect+manifest", origin+"/start")
	icon("site-icon too big, raster, then svg", origin+"/two/")
	icon("site-icon 404 page, favicon by content", "  "+origin+"/nothing  ")
	icon("site-icon text page", origin+"/m.json")
	add("site-icon no url", c.get("/api/system/site-icon"))
	add("site-icon empty", c.get("/api/system/site-icon?url="))
	add("site-icon no dot", c.get("/api/system/site-icon?url=intranet"))
	add("site-icon two urls", c.get("/api/system/site-icon?url=a.com&url=b.com"))
	add("site-icon ftp", c.get("/api/system/site-icon?url="+url.QueryEscape("ftp://a.com/x")))
	goldenCompare(t, "system_b65.golden", lines)
}
