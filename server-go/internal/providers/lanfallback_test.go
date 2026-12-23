package providers

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A LAN host Alma bypasses its proxy for is still reached through the
// proxy when direct does not connect: a company network whose own
// .internal / 10.x servers sit behind the local Clash (Discord: TheSiren).
// A host the user's own bypass list names stays direct only.
func TestLANBypassFallsBackToProxy(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "via "+r.Host)
	}))
	defer up.Close()
	proxyAddr, targets := connectProxy(t, strings.TrimPrefix(up.URL, "http://"))
	host, port, _ := strings.Cut(proxyAddr, ":")
	const target = "http://llm.thesiren.internal/v1/models"

	db := llmDB(t, `{"proxy":{"enabled":true,"type":"http","host":"`+host+`","port":`+port+`},"llmTimeout":0}`)
	f := &netFetcher{DB: db, Plain: true}
	for i := 0; i < 2; i++ { // the second rides the same tunnel
		res, err := f.Fetch(context.Background(), target, nil)
		if err != nil {
			t.Fatalf("fetch %d: %v", i, err)
		}
		if got := res.Text(); got != "via llm.thesiren.internal" {
			t.Fatalf("fetch %d: %q", i, got)
		}
	}
	fetch := LLMFetch(LLMFetchOptions{DB: db})
	req, _ := http.NewRequest(http.MethodPost, "http://llm2.thesiren.internal/v1/chat/completions", strings.NewReader("{}"))
	resp, err := fetch(req)
	if err != nil {
		t.Fatalf("LLM fetch: %v", err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(b) != "via llm2.thesiren.internal" {
		t.Fatalf("LLM fetch: %q", b)
	}
	if got := targets(); len(got) != 2 || got[0] != "llm.thesiren.internal:80" || got[1] != "llm2.thesiren.internal:80" {
		t.Fatalf("CONNECT targets %v", got)
	}

	db = llmDB(t, `{"proxy":{"enabled":true,"type":"http","host":"`+host+`","port":`+port+`,"bypass":"*.nope.internal"},"llmTimeout":0}`)
	if _, err := (&netFetcher{DB: db, Plain: true}).Fetch(context.Background(), "http://llm.nope.internal/v1/models", nil); err == nil {
		t.Fatal("a host the user bypasses went through the proxy")
	}
	if got := targets(); len(got) != 2 {
		t.Fatalf("CONNECT targets %v", got)
	}
}

// A proxy on this computer (Clash, Surge) routes LAN addresses itself, so
// a LAN host goes through it first and direct only when it fails; a proxy
// elsewhere keeps direct first (Discord: TheSiren).
func TestLANProxyFirstForLocalProxy(t *testing.T) {
	for host, want := range map[string]bool{"127.0.0.1": true, "localhost": true, "::1": true, "[::1]": true, "10.0.0.2": false, "proxy.corp": false} {
		if got := lanProxyFirst(proxySettings{Host: host}); got != want {
			t.Errorf("lanProxyFirst(%q) = %v", host, got)
		}
	}
	var tried []string
	dial := func(name string, fail bool) func(ctx context.Context, network, addr string) (net.Conn, error) {
		return func(ctx context.Context, network, addr string) (net.Conn, error) {
			tried = append(tried, name)
			if fail {
				return nil, errors.New(name + " failed")
			}
			a, b := net.Pipe()
			b.Close()
			return a, nil
		}
	}
	c, err := lanFallbackDial(dial("direct", false), dial("proxy", false), "127.0.0.1:7890", true)(context.Background(), "tcp", "10.1.2.3:443")
	if err != nil || strings.Join(tried, ",") != "proxy" {
		t.Fatalf("both up: %v %v", tried, err)
	}
	c.Close()

	tried = nil
	d := lanFallbackDial(dial("direct", false), dial("proxy", true), "127.0.0.1:7890", true)
	if c, err = d(context.Background(), "tcp", "10.1.2.4:443"); err != nil || strings.Join(tried, ",") != "proxy,direct" {
		t.Fatalf("proxy down: %v %v", tried, err)
	}
	c.Close()
	tried = nil
	if c, err = d(context.Background(), "tcp", "10.1.2.4:443"); err != nil || strings.Join(tried, ",") != "direct" {
		t.Fatalf("remembered direct: %v %v", tried, err)
	}
	c.Close()

	tried = nil
	if _, err = lanFallbackDial(dial("direct", true), dial("proxy", true), "127.0.0.1:7890", true)(context.Background(), "tcp", "10.1.2.5:443"); err == nil || err.Error() != "direct failed" {
		t.Fatalf("both down: %v", err)
	}

	tried = nil
	if c, err = lanFallbackDial(dial("direct", false), dial("proxy", false), "proxy.corp:3128", false)(context.Background(), "tcp", "10.1.2.6:443"); err != nil || strings.Join(tried, ",") != "direct" {
		t.Fatalf("remote proxy: %v %v", tried, err)
	}
	c.Close()
}

// A local proxy says yes to CONNECT before it dials (Clash, Surge), so a
// LAN server it cannot reach closes without a byte: the request goes again
// by the direct route, body and all, and the next ones start there
// (Discord: panda, "Post …: EOF").
func TestLANProxyThatOnlyClosesGoesDirect(t *testing.T) {
	for _, scheme := range []string{"http", "https"} {
		t.Run(scheme, func(t *testing.T) {
			h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				b, _ := io.ReadAll(r.Body)
				io.WriteString(w, "got "+string(b))
			})
			up := httptest.NewUnstartedServer(h)
			if scheme == "https" {
				up.StartTLS()
			} else {
				up.Start()
			}
			defer up.Close()
			const proxy = "127.0.0.1:7890"
			var direct, viaProxy int
			directUp, proxyUp := true, false
			toServer := func(ctx context.Context) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "tcp", up.Listener.Addr().String())
			}
			tr := baseTransport()
			tr.DisableKeepAlives = true
			if scheme == "https" {
				tr.TLSClientConfig = up.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
				tr.TLSClientConfig.ServerName = "example.com"
			}
			tr.DialContext = lanFallbackDial(func(ctx context.Context, _, _ string) (net.Conn, error) {
				direct++
				if !directUp {
					return nil, errors.New("direct failed")
				}
				return toServer(ctx)
			}, func(ctx context.Context, _, _ string) (net.Conn, error) {
				viaProxy++
				if proxyUp {
					return toServer(ctx)
				}
				a, b := net.Pipe()
				go func() { // reads what comes and hangs up
					b.Read(make([]byte, 4096))
					b.Close()
				}()
				return a, nil
			}, proxy, true)
			rt := lanRetry{Transport: tr, proxy: proxy}
			post := func(url string, plain bool) (string, error) {
				var body io.Reader = strings.NewReader("hello")
				if plain { // no GetBody
					body = io.MultiReader(body)
				}
				req, _ := http.NewRequest(http.MethodPost, url, body)
				res, err := (&http.Client{Transport: rt}).Do(req)
				if err != nil {
					return "", err
				}
				defer res.Body.Close()
				b, _ := io.ReadAll(res.Body)
				return string(b), nil
			}

			url := scheme + "://10.9.8.7/v1/chat/completions"
			if got, err := post(url, false); err != nil || got != "got hello" || viaProxy != 1 || direct != 1 {
				t.Fatalf("first: %q %v, proxy %d, direct %d", got, err, viaProxy, direct)
			}
			if got, err := post(url, false); err != nil || got != "got hello" || viaProxy != 1 || direct != 2 {
				t.Fatalf("remembered: %q %v, proxy %d, direct %d", got, err, viaProxy, direct)
			}
			// Direct stopped working and the proxy came back.
			directUp, proxyUp = false, true
			if got, err := post(url, false); err != nil || got != "got hello" || viaProxy != 2 {
				t.Fatalf("back on the proxy: %q %v, proxy %d", got, err, viaProxy)
			}
			// Another host, a body that cannot be asked for again.
			directUp, proxyUp = true, false
			if got, err := post(scheme+"://10.9.8.6:8443/v1", true); err != nil || got != "got hello" {
				t.Fatalf("streamed body: %q %v", got, err)
			}
			// Neither works: one more try, then the error.
			directUp = false
			n := viaProxy
			if got, err := post(scheme+"://10.9.8.5/v1", false); err == nil || viaProxy > n+2 {
				t.Fatalf("both down: %q %v, proxy %d more", got, err, viaProxy-n)
			}
		})
	}
}

// Only a local proxy's LAN route gets the retry.
func TestTransportForLANRetry(t *testing.T) {
	p := proxySettings{Enabled: true, Type: "http", Host: "127.0.0.1", Port: 7890}
	if tr, err := transportFor(netSettings{LANFallback: p}, false); err != nil {
		t.Fatal(err)
	} else if _, ok := tr.(lanRetry); !ok {
		t.Fatalf("local proxy: %T", tr)
	}
	p.Host = "10.0.0.2"
	for name, s := range map[string]netSettings{"remote proxy": {LANFallback: p}, "proxied host": {Proxy: p}, "none": {}} {
		if tr, err := transportFor(s, false); err != nil {
			t.Fatal(err)
		} else if _, ok := tr.(*http.Transport); !ok {
			t.Fatalf("%s: %T", name, tr)
		}
	}
}
