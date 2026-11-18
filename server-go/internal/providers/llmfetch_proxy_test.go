package providers

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// connectProxy is an HTTP proxy that tunnels every CONNECT to upstream,
// whatever host it names, and records the CONNECT targets.
func connectProxy(t *testing.T, upstream string) (addr string, targets func() []string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	var mu sync.Mutex
	var seen []string
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				br := bufio.NewReader(c)
				req, err := http.ReadRequest(br)
				if err != nil || req.Method != http.MethodConnect {
					return
				}
				mu.Lock()
				seen = append(seen, req.Host)
				mu.Unlock()
				up, err := net.Dial("tcp", upstream)
				if err != nil {
					io.WriteString(c, "HTTP/1.1 502 Bad Gateway\r\n\r\n")
					return
				}
				defer up.Close()
				io.WriteString(c, "HTTP/1.1 200 Connection established\r\n\r\n")
				go io.Copy(up, br)
				io.Copy(c, up)
			}()
		}
	}()
	return ln.Addr().String(), func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), seen...)
	}
}

// B10: network.proxy type "system" — the provider fetch routes through the
// proxy Node resolved for the request's origin, and goes direct when Node
// answers null, fails, or is not wired.
func TestLLMFetchSystemProxy(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "via "+r.Host)
	}))
	defer up.Close()
	proxyAddr, targets := connectProxy(t, strings.TrimPrefix(up.URL, "http://"))
	db := llmDB(t, `{"proxy":{"enabled":true,"type":"system"},"llmTimeout":0}`)
	const target = "http://upstream.b10.invalid/v1/chat/completions"

	var asked []string
	answer := "http://" + proxyAddr
	var answerErr error
	fetch := LLMFetch(LLMFetchOptions{DB: db, ResolveSystemProxy: func(ctx context.Context, origin string) (string, error) {
		asked = append(asked, origin)
		return answer, answerErr
	}})
	do := func() (string, error) {
		req, _ := http.NewRequest(http.MethodPost, target, strings.NewReader("{}"))
		resp, err := fetch(req)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b), nil
	}

	if body, err := do(); err != nil || body != "via upstream.b10.invalid" {
		t.Fatalf("proxied: %q, %v", body, err)
	}
	if got := targets(); len(got) != 1 || got[0] != "upstream.b10.invalid:80" {
		t.Fatalf("CONNECT targets = %v", got)
	}
	if len(asked) != 1 || asked[0] != "http://upstream.b10.invalid" {
		t.Fatalf("resolver asked %v", asked)
	}

	// null, a failed lookup and an unparseable answer all go direct: the
	// .invalid host does not resolve, so the fetch fails without the proxy.
	for _, c := range []struct {
		uri string
		err error
	}{{"", nil}, {"http://127.0.0.1:1", errors.New("bridge down")}, {"http://", nil}} {
		answer, answerErr = c.uri, c.err
		if _, err := do(); err == nil {
			t.Fatalf("answer %q/%v: the fetch did not go direct", c.uri, c.err)
		}
	}
	if got := targets(); len(got) != 1 {
		t.Fatalf("direct requests went through the proxy: %v", got)
	}

	// Loopback targets never ask.
	n := len(asked)
	req, _ := http.NewRequest(http.MethodGet, up.URL, nil)
	resp, err := fetch(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if len(asked) != n {
		t.Fatal("a loopback target asked for the system proxy")
	}

	// No resolver wired: direct.
	plain := LLMFetch(LLMFetchOptions{DB: db})
	req, _ = http.NewRequest(http.MethodGet, target, nil)
	if _, err := plain(req); err == nil {
		t.Fatal("without a resolver the fetch must go direct")
	}
}

func TestProxySettingsFromURI(t *testing.T) {
	cases := []struct {
		in   string
		want proxySettings
		ok   bool
	}{
		{"http://127.0.0.1:7890", proxySettings{Enabled: true, Type: "http", Host: "127.0.0.1", Port: 7890}, true},
		{"https://p.example", proxySettings{Enabled: true, Type: "https", Host: "p.example", Port: 443}, true},
		{"http://p.example", proxySettings{Enabled: true, Type: "http", Host: "p.example", Port: 80}, true},
		{"socks5://10.0.0.1:1080", proxySettings{Enabled: true, Type: "socks5", Host: "10.0.0.1", Port: 1080}, true},
		{"http://u%40x:p%3Aw@h:8", proxySettings{Enabled: true, Type: "http", Host: "h", Port: 8, Username: "u@x", Password: "p:w"}, true},
		{"http://[::1]:3128", proxySettings{Enabled: true, Type: "http", Host: "::1", Port: 3128}, true},
		{"http://", proxySettings{}, false},
		{"::bad", proxySettings{}, false},
	}
	for _, c := range cases {
		got, ok := proxySettingsFromURI(c.in)
		if ok != c.ok || got != c.want {
			t.Fatalf("%s = %+v, %v; want %+v, %v", c.in, got, ok, c.want, c.ok)
		}
	}
}

// #7: a manual http(s) proxy whose port is not an integer fails like Node's
// networkFetch (undici's ProxyAgent cannot parse http://host:8080.5): the
// TypeError "Invalid URL", ERR_INVALID_URL, unwrapped, before any request.
// Loopback targets never take the proxy; socks5 keeps Go's old fallback.
func TestLLMFetchInvalidProxyPort(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "direct") }))
	defer up.Close()
	for _, typ := range []string{"http", "https"} {
		db := llmDB(t, `{"proxy":{"enabled":true,"type":"`+typ+`","host":"127.0.0.1","port":8080.5},"llmTimeout":0}`)
		fetch := LLMFetch(LLMFetchOptions{DB: db})
		req, _ := http.NewRequest(http.MethodPost, "http://upstream.b7.invalid/v1/chat/completions", strings.NewReader("{}"))
		_, err := fetch(req)
		if err != errInvalidProxyURL {
			t.Fatalf("%s: err = %v, want errInvalidProxyURL", typ, err)
		}
		n, _ := err.(interface{ Name() string })
		c, _ := err.(interface{ Code() string })
		if err.Error() != "Invalid URL" || n == nil || n.Name() != "TypeError" || c == nil || c.Code() != "ERR_INVALID_URL" {
			t.Fatalf("%s: error %q %v %v", typ, err, n, c)
		}
		req, _ = http.NewRequest(http.MethodGet, up.URL, nil)
		resp, err := fetch(req)
		if err != nil {
			t.Fatalf("%s loopback: %v", typ, err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if string(b) != "direct" {
			t.Fatalf("%s loopback: %q", typ, b)
		}
	}
	if invalidProxyURL(proxySettings{Enabled: true, Type: "socks5", Host: "h", Port: -1}) {
		t.Fatal("socks5 must not take the Invalid URL path")
	}
	if invalidProxyURL(proxySettings{Enabled: true, Type: "http", Host: "h", Port: 8080}) {
		t.Fatal("an integer port is valid")
	}
}
