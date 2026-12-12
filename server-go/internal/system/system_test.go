package system

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

func TestB65CleanFont(t *testing.T) {
	for in, want := range map[string]string{
		"Arial":           "Arial",
		"Helvetica Neue":  "Helvetica Neue",
		`"Quoted" Name`:   `Quoted" Name`,
		`'Single'`:        "Single",
		`Ends'`:           "Ends",
		`'Starts`:         "Starts",
		`"`:               "",
		`a+b`:             "a+b",
		"Noto\u00a0Sans'": "Noto\u00a0Sans'",
		"'In Space'":      "'In Space'",
		"x'":              "x",
	} {
		got, ok := cleanFont(in)
		if !ok || got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	if _, ok := cleanFont(`\U559c`); ok {
		t.Fatal("an escaped name is Node's")
	}
}

func TestB65SortFonts(t *testing.T) {
	l := []string{"zapf", "Arial", "arial", "Ångström", "Book", ".SF", "10x"}
	sortFonts(l)
	if got := strings.Join(l, ","); got != ".SF,10x,Ångström,arial,Arial,Book,zapf" {
		t.Fatal(got)
	}
}

func TestB65FontsRoute(t *testing.T) {
	fams := []string{"Zed", "Helvetica Neue", "Arial"}
	ok := true
	s := &Service{Families: func(context.Context) ([]string, bool) { return fams, ok }}
	reg := router.New("")
	s.Register(reg)
	if got := jsonx.MarshalString(routetest.Obj(t, reg, "GET", "/api/system/fonts", "", 200)); got != `{"fonts":["Arial","Helvetica Neue","Zed"]}` {
		t.Fatal(got)
	}
	ok = false
	if _, err := routetest.Do(t, reg, "GET", "/api/system/fonts", ""); !errors.Is(err, httpx.ErrDefer) || httpx.DeferWhy(err) != "font lookup" {
		t.Fatal(err)
	}
	ok, fams = true, []string{`A\u0041`}
	if _, err := routetest.Do(t, reg, "GET", "/api/system/fonts", ""); httpx.DeferWhy(err) != "font name escape" {
		t.Fatal(err) // G437
	}
	if got := jsonx.MarshalString(routetest.Obj(t, reg, "GET", "/api/system/installed-apps", "", 200)); got != `{"supported":false,"apps":[]}` {
		t.Fatal(got)
	}
}

func TestB65NormalizeSiteURL(t *testing.T) {
	for in, want := range map[string]string{
		" example.com ":                          "https://example.com/",
		"HTTP://Example.COM:80/a/./b/../c?q=1#f": "http://example.com/a/c?q=1#f",
		"localhost:3000/x":                       "https://localhost:3000/x",
		"127.0.0.1:8080":                         "https://127.0.0.1:8080/",
		"https://a.b:443":                        "https://a.b/",
		"https://a.b/x/..":                       "https://a.b/",
		"intranet":                               "",
		"":                                       "",
		"ftp://a.b":                              "",
		"javascript:alert(1)":                    "!", // https://javascript:alert(1): a bad port
		"mailto:x@y.z":                           "!",
	} {
		u, err := normalizeSiteURL(in)
		got := ""
		if err != nil {
			got = "!"
		} else if u != nil {
			got = u.href()
		}
		if got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	for _, in := range []string{"a b.com", "xn--x.com", "a.b/é", `a.b\x`, "1.2.3", "a.0x1", "a.b:99999", "a.b/%2e/", "a.b/'"} {
		if _, err := normalizeSiteURL(in); err == nil {
			t.Errorf("%q: should be Node's", in)
		}
	}
}

func TestB65ResolveRef(t *testing.T) {
	base, _ := parseAbsolute("https://s.io/dir/page.html?x=1#top")
	for in, want := range map[string]string{
		"/favicon.ico":           "https://s.io/favicon.ico",
		"icon.png":               "https://s.io/dir/icon.png",
		"../i.svg?v=2":           "https://s.io/i.svg?v=2",
		"./a/../b.png":           "https://s.io/dir/b.png",
		"//cdn.s.io/x.png":       "https://cdn.s.io/x.png",
		"HTTP://Other.io":        "http://other.io/",
		"?v=3":                   "https://s.io/dir/page.html?v=3",
		"#frag":                  "https://s.io/dir/page.html?x=1#frag",
		"data:image/png;base64,": "",
		"mailto:a@b":             "",
	} {
		got, err := resolveRef(in, base)
		if err != nil || got != want {
			t.Errorf("%q: %q %v, want %q", in, got, err, want)
		}
	}
	for _, in := range []string{" /x", "http:x", `\x`, "é.png", "/a b"} {
		if _, err := resolveRef(in, base); err == nil {
			t.Errorf("%q: should be Node's", in)
		}
	}
}

func TestB65ParseIconLinks(t *testing.T) {
	base, _ := parseAbsolute("https://s.io/")
	html := `<head><LINK rel="Icon" href="/a.png" sizes="16x16 32X32 any">
<link rel='apple-touch-icon' href=t.png>
<link href="/m.svg" rel="mask-icon">
<link rel="shortcut icon" type="image/svg+xml" href="/v">
<link rel="stylesheet" href="/s.css"><link rel="manifest" href="/site.webmanifest"><link rel="manifest" href="/2nd">
<link rel="icon" href=""><link rel="icon"></head>`
	icons, manifest, err := parseIconLinks(html, base)
	if err != nil || manifest != "https://s.io/site.webmanifest" {
		t.Fatal(manifest, err)
	}
	var got []string
	for _, c := range icons {
		got = append(got, c.url+" "+jsonx.MarshalString(c.size)+" "+jsonx.MarshalString(c.svg))
	}
	if g := strings.Join(got, "|"); g != "https://s.io/a.png 32 false|https://s.io/t.png 180 false|https://s.io/v 0 true" {
		t.Fatal(g)
	}
	if _, _, err := parseIconLinks(`<lin`+"\u212a"+` rel=icon href=/x>`, base); err == nil {
		t.Fatal("Kelvin sign: Node's")
	}
}

func TestB65ManifestIcons(t *testing.T) {
	base, _ := parseAbsolute("https://s.io/app/m.json")
	c, err := manifestIcons(`{"icons":[{"src":"i/512.png","sizes":"512x512","purpose":"maskable"},{"src":"i/192.png","sizes":"192x192","purpose":"any maskable"},{"src":"i/v.svg"},"x",{"src":""},{"src":"/t","type":"image/svg+xml"}]}`, base)
	if err != nil || len(c) != 3 || c[0].url != "https://s.io/app/i/192.png" || c[0].size != 192 || !c[1].svg || !c[2].svg || c[2].url != "https://s.io/t" {
		t.Fatalf("%+v %v", c, err)
	}
	for _, in := range []string{`null`, `{"icons":3}`, `{"icons":[null]}`, `{"icons":[{"src":"a","sizes":5}]}`, "\ufeff{}", `nope`} {
		if c, err := manifestIcons(in, base); err != nil || len(c) != 0 {
			t.Errorf("%s: %v %v", in, c, err)
		}
	}
	if _, err := manifestIcons(`{"icons":[{"src":"a","type":false}]}`, base); err == nil {
		t.Fatal("false.includes: Node's")
	}
}

func TestB65Rank(t *testing.T) {
	r := rankCandidates([]candidate{{"a", 16, false}, {"b", 0, true}, {"c", 180, false}, {"a", 999, false}, {"d", 63, false}, {"e", 64, false}})
	var got []string
	for _, c := range r {
		got = append(got, c.url)
	}
	if g := strings.Join(got, ""); g != "cebda" {
		t.Fatal(g)
	}
}

func TestB65SiteIcon(t *testing.T) {
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`)
	pages := map[string]*Fetched{
		"https://s.io/":            {Body: []byte(`<link rel=icon href=/big.png sizes=512x512><link rel=icon href=/i.svg>`), Type: "text/html; charset=utf-8", FinalURL: "https://www.s.io/home"},
		"https://www.s.io/big.png": {Body: []byte("PNG"), Type: "image/png"},
		"https://www.s.io/i.svg":   {Body: svg, Type: "application/octet-stream"},
	}
	var asked []string
	unported := ""
	s := &Service{Fetch: func(_ context.Context, u string, _ int) (*Fetched, bool) {
		asked = append(asked, u)
		if u == unported {
			return nil, false
		}
		return pages[u], true
	}}
	reg := router.New("")
	s.Register(reg)
	o := routetest.Obj(t, reg, "GET", "/api/system/site-icon?url=s.io", "", 200)
	if o.Val("dataUrl") != "data:image/svg+xml;base64,PHN2ZyB4bWxucz0iaHR0cDovL3d3dy53My5vcmcvMjAwMC9zdmciLz4=" {
		t.Fatal(jsonx.MarshalString(o))
	}
	if g := strings.Join(asked, " "); g != "https://s.io/ https://www.s.io/big.png https://www.s.io/i.svg" {
		t.Fatal(g)
	}
	// Nothing but rasters: the Google service is the last try.
	asked = nil
	delete(pages, "https://www.s.io/i.svg")
	if e := routetest.Obj(t, reg, "GET", "/api/system/site-icon?url=s.io", "", 404); e.Val("error") != "No icon found" {
		t.Fatal(jsonx.MarshalString(e))
	}
	if g := strings.Join(asked, " "); g != "https://s.io/ https://www.s.io/big.png https://www.s.io/i.svg https://www.s.io/favicon.ico https://www.google.com/s2/favicons?domain=www.s.io&sz=128" {
		t.Fatal(g)
	}
	asked = nil
	for _, q := range []string{"", "?url=", "?url=a&url=b", "?url=intranet"} {
		routetest.Obj(t, reg, "GET", "/api/system/site-icon"+q, "", 404)
	}
	if len(asked) != 0 {
		t.Fatal(asked)
	}
	unported = "https://www.s.io/big.png"
	if _, err := routetest.Do(t, reg, "GET", "/api/system/site-icon?url=s.io", ""); !errors.Is(err, httpx.ErrDefer) {
		t.Fatal(err)
	}
}

// TestB65PlatformFamilies reads this machine's fonts (ALMA_TEST_REAL_FONTS=1).
func TestB65PlatformFamilies(t *testing.T) {
	if os.Getenv("ALMA_TEST_REAL_FONTS") != "1" {
		t.Skip("set ALMA_TEST_REAL_FONTS=1")
	}
	l, ok := platformFamilies(context.Background())
	if !ok || len(l) == 0 {
		t.Fatal("no fonts")
	}
	t.Logf("%d families, e.g. %q", len(l), l[:min(5, len(l))])
}
