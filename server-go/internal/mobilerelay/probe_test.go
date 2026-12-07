package mobilerelay

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestProbeHealthzURL(t *testing.T) {
	for in, want := range map[string]string{
		"https://relay.example.com":      "https://relay.example.com/healthz",
		"https://relay.example.com/":     "https://relay.example.com/healthz",
		"wss://relay.example.com/r/?x=1": "https://relay.example.com/r/healthz",
		"ws://10.0.0.2:8080":             "http://10.0.0.2:8080/healthz",
	} {
		if got, err := healthzURL(in); err != nil || got != want {
			t.Errorf("healthzURL(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "relay.example.com", "ftp://x"} {
		if _, err := healthzURL(bad); err == nil {
			t.Errorf("healthzURL(%q) took it", bad)
		}
	}
}

func TestProbeHealthz(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"edition":"node","version":"1.4.0","protocol":3,"agents":2}`))
	}))
	defer srv.Close()
	out := probeHealthz(context.Background(), srv.Client(), srv.URL)
	if out.Val("ok") != true || out.Val("version") != "1.4.0" || out.Val("edition") != "node" {
		t.Fatalf("probe = %s", out)
	}
	for _, k := range []string{"connectMs", "tlsMs", "firstByteMs", "totalMs"} {
		if _, ok := out.Val(k).(float64); !ok {
			t.Errorf("%s missing: %s", k, out)
		}
	}
	if out.Has("dnsMs") {
		t.Errorf("an IP literal reported a DNS time: %s", out)
	}

	// Two probes, two connections: the second still times connect and TLS.
	if again := probeHealthz(context.Background(), srv.Client(), srv.URL); !again.Has("tlsMs") {
		t.Errorf("second probe reused a connection: %s", again)
	}

	notRelay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`<html>hi</html>`))
	}))
	defer notRelay.Close()
	if out := probeHealthz(context.Background(), nil, notRelay.URL); out.Val("error") != "not an Alma relay (/healthz)" || out.Has("ok") {
		t.Errorf("a web page passed as a relay: %s", out)
	}

	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	if out := probeHealthz(context.Background(), nil, gone.URL); !out.Has("error") {
		t.Errorf("a closed port answered: %s", out)
	}
}

func TestProbeTunnelNotConnected(t *testing.T) {
	rt := NewRuntime(RuntimeConfig{})
	out := probeTunnel(context.Background(), rt)
	if out.Val("state") != "stopped" || out.Has("rttMs") {
		t.Fatalf("tunnel = %s", out)
	}
	if _, err := rt.PingRTT(context.Background()); err != errNotConnected {
		t.Fatalf("PingRTT without a client = %v", err)
	}
}

func TestClientPingRTT(t *testing.T) {
	relay := newMockRelay(t)
	c := startClient(t, ClientConfig{ServerURL: relay.srv.URL, ConnectCode: "plain-code"}, fastTiming)
	a := relay.accept(t)
	a.register(t, 3)
	waitState(t, c, "connected")
	d, err := c.PingRTT(context.Background())
	if err != nil || d <= 0 || d > 2*time.Second {
		t.Fatalf("PingRTT = %v, %v", d, err)
	}
}
