package providers

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

func TestB58ProxyTest(t *testing.T) {
	var mu sync.Mutex
	ipBody, country, status := "  203.0.113.7\n", `{"country":"us"}`, 200
	var paths []string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.Host+r.URL.Path)
		ib, cb, st := ipBody, country, status
		mu.Unlock()
		if r.Host == "slow.b58.invalid" {
			time.Sleep(300 * time.Millisecond)
		}
		if strings.HasPrefix(r.Host, "country.") {
			if cb == "" {
				w.WriteHeader(404)
				return
			}
			w.Write([]byte(cb))
			return
		}
		w.WriteHeader(st)
		w.Write([]byte(ib))
	}))
	defer up.Close()
	addr, targets := connectProxy(t, strings.TrimPrefix(up.URL, "http://"))
	host, port, _ := net.SplitHostPort(addr)
	old := countryLookupBase
	countryLookupBase = "http://country.b58.invalid/"
	defer func() { countryLookupBase = old }()

	s := &Service{}
	reg := router.New("")
	s.RegisterProxyTest(reg)
	proxy := `{"enabled":true,"host":"` + host + `","port":` + port + `}`
	call := func(body string) (string, error) {
		rec, err := routetest.Do(t, reg, "POST", "/api/settings/test-proxy", body)
		if err != nil {
			return "", err
		}
		out := rec.Body.String()
		if i := strings.Index(out, `"latencyMs":`); i >= 0 {
			j := i + len(`"latencyMs":`)
			k := j
			for k < len(out) && out[k] >= '0' && out[k] <= '9' {
				k++
			}
			out = out[:j] + "N" + out[k:]
		}
		return out, nil
	}
	check := func(name, body, want string) {
		t.Helper()
		got, err := call(body)
		if err != nil || got != want {
			t.Fatalf("%s: %v\n got %s\nwant %s", name, err, got, want)
		}
	}
	deferred := func(name, body string) {
		t.Helper()
		if _, err := call(body); !errors.Is(err, httpx.ErrDefer) {
			t.Fatalf("%s: want defer, got %v", name, err)
		}
	}

	check("no proxy", `{}`, `{"ok":false,"error":"Proxy disabled"}`)
	check("disabled", `{"proxy":{"enabled":false,"host":"x"}}`, `{"ok":false,"error":"Proxy disabled"}`)
	check("no host", `{"proxy":{"enabled":1}}`, `{"ok":false,"error":"Proxy host/port required"}`)
	deferred("system", `{"proxy":{"enabled":true,"type":"system"}}`)
	deferred("fractional port", `{"proxy":{"enabled":true,"host":"h","port":1.5}}`)
	deferred("odd host", `{"proxy":{"enabled":true,"host":"a b","port":1}}`)
	deferred("numeric host", `{"proxy":{"enabled":true,"host":"1.2.3","port":1}}`)
	deferred("url type", `{"proxy":`+proxy+`,"url":1}`)
	deferred("timeout type", `{"proxy":`+proxy+`,"timeoutMs":"5"}`)
	deferred("not json", ``)

	check("ok", `{"proxy":`+proxy+`,"url":"http://ip.b58.invalid/"}`,
		`{"ok":true,"status":200,"latencyMs":N,"ip":"203.0.113.7","countryCode":"us","countryFlag":"🇺🇸"}`)
	if got := targets(); len(got) != 2 || got[0] != "ip.b58.invalid:80" || got[1] != "country.b58.invalid:80" {
		t.Fatalf("CONNECT targets %v", got)
	}
	mu.Lock()
	if len(paths) != 2 || paths[1] != "country.b58.invalid/203.0.113.7" {
		t.Fatalf("paths %v", paths)
	}
	mu.Unlock()

	set := func(ib, cb string, st int) { mu.Lock(); ipBody, country, status = ib, cb, st; mu.Unlock() }
	u := `,"url":"http://ip.b58.invalid/"`
	set("1.1.1.1", "", 200)
	check("lookup 404", `{"proxy":`+proxy+u+`}`, `{"ok":true,"status":200,"latencyMs":N,"ip":"1.1.1.1"}`)
	set("1.1.1.1", `{"country":"USA"}`, 200)
	check("3 letters", `{"proxy":`+proxy+u+`}`, `{"ok":true,"status":200,"latencyMs":N,"ip":"1.1.1.1","countryCode":"USA"}`)
	set("1.1.1.1", `{"country":null}`, 200)
	check("null", `{"proxy":`+proxy+u+`}`, `{"ok":true,"status":200,"latencyMs":N,"ip":"1.1.1.1","countryCode":null}`)
	set("1.1.1.1", `{"country":["a","b"]}`, 200)
	check("array", `{"proxy":`+proxy+u+`}`, `{"ok":false,"error":"countryCode.toUpperCase is not a function"}`)
	set("1.1.1.1", `not json`, 200)
	check("bad json", `{"proxy":`+proxy+u+`}`, `{"ok":true,"status":200,"latencyMs":N,"ip":"1.1.1.1"}`)
	set(" \n", `{"country":"us"}`, 200)
	check("empty ip", `{"proxy":`+proxy+u+`}`, `{"ok":true,"status":200,"latencyMs":N,"ip":""}`)
	set("x", "", 503)
	check("503", `{"proxy":`+proxy+u+`}`, `{"ok":false,"status":503,"latencyMs":N,"error":"HTTP 503"}`)
	check("timeout", `{"proxy":`+proxy+`,"url":"http://slow.b58.invalid/","timeoutMs":50}`, `{"ok":false,"error":"Proxy test timeout"}`)
	check("refused", `{"proxy":{"enabled":true,"host":"127.0.0.1","port":1},"url":"http://ip.b58.invalid/"}`, `{"ok":false,"error":"fetch failed"}`)
}

func TestB58Helpers(t *testing.T) {
	for h, want := range map[string]bool{
		"proxy.local": true, "127.0.0.1": true, "[::1]": true, "a_b": true,
		"1.2.3": false, "1.2.3.04": false, "0x7f.1": false, "::1": false, "[::0:1]": false, "a..b": false, "": false,
	} {
		if got := proxyHostOK(h); got != want {
			t.Errorf("proxyHostOK(%q) = %v", h, got)
		}
	}
	if got := encodeURIComponent("a b/č"); got != "a%20b%2F%C4%8D" {
		t.Fatal(got)
	}
	if jsTimerDelay(0) != time.Millisecond || jsTimerDelay(1e12) != time.Millisecond || jsTimerDelay(5.9) != 5*time.Millisecond {
		t.Fatal("delay")
	}
}
