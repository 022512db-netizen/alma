package app

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// rcNetFakeComputer makes rcNetOpenFn dial from here, as the host's
// /ws/net-tunnel would, recording which computer each dial asked for.
func rcNetFakeComputer(t *testing.T) (*atomic.Int32, *atomic.Value) {
	t.Helper()
	var dials atomic.Int32
	var lastID atomic.Value
	host := fakeHostOpen(&dials)
	old := rcNetOpenFn
	rcNetOpenFn = func(id, addr string, h herdr.RemoteSocketHandlers) (hoNetSocket, error) {
		lastID.Store(id)
		return host(hoNetTunnelPath+"?to="+url.QueryEscape(addr), h), nil
	}
	t.Cleanup(func() { rcNetOpenFn = old })
	return &dials, &lastID
}

// Discord: _hyvex_a — with another computer's chat shown, the in-app
// browser's pages (its LAN's http://10.x NAS, an https site) load through
// that computer, not from here.
func TestRcNetProxyBrowsesThroughTheComputer(t *testing.T) {
	lan := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "office lan "+r.URL.Path)
	}))
	defer lan.Close()
	secure := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "office secure "+r.URL.Path)
	}))
	defer secure.Close()

	dials, lastID := rcNetFakeComputer(t)
	px, err := rcNetProxyFor("office-win-1")
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := rcNetProxyFor("office-win-1"); again != px {
		t.Fatal("the same computer got a second proxy (WebView2 would start another browser)")
	}
	c := hoNetClient(px)
	for _, tc := range []struct{ url, want string }{
		{lan.URL + "/nas", "office lan /nas"},
		{secure.URL + "/intranet", "office secure /intranet"},
	} {
		resp, err := c.Get(tc.url)
		if err != nil {
			t.Fatalf("%s: %v", tc.url, err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if string(body) != tc.want {
			t.Fatalf("%s: %q", tc.url, body)
		}
	}
	if dials.Load() < 2 || lastID.Load() != "office-win-1" {
		t.Fatalf("dials %d through %v", dials.Load(), lastID.Load())
	}
}

// The computer out of reach: the page says so, not a bare "EOF".
func TestRcNetComputerUnreachableSaysWhy(t *testing.T) {
	old := rcNetOpenFn
	rcNetOpenFn = func(string, string, herdr.RemoteSocketHandlers) (hoNetSocket, error) {
		return nil, errors.New("Not connected to the computer")
	}
	t.Cleanup(func() { rcNetOpenFn = old })
	px, err := rcNetProxyFor("office-win-down")
	if err != nil {
		t.Fatal(err)
	}
	resp, err := hoNetClient(px).Get("http://10.56.35.70/")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadGateway || !strings.Contains(string(body), "10.56.35.70") ||
		!strings.Contains(string(body), "Not connected to the remote computer") {
		t.Fatalf("status %d body %q", resp.StatusCode, body)
	}
}

func TestRcNetProxyIsForRemoteComputersOnly(t *testing.T) {
	for _, id := range []string{"", herdr.LocalHostID} {
		if _, err := rcNetProxyFor(id); err == nil {
			t.Fatalf("%q got a proxy", id)
		}
	}
}

// A remote chat's tabs keep their own cookies, apart from this computer's
// sessions, whose proxy is Settings → Network's.
func TestRcNetSessionName(t *testing.T) {
	if got := rcNetSessionName("h1", ""); got != "alma-browser-remote-h1" {
		t.Fatal(got)
	}
	if got := rcNetSessionName("h1", "work"); got != "alma-browser-remote-h1-env-work" {
		t.Fatal(got)
	}
}

func TestZ4ForwardErrNamesTheSiteAndProxy(t *testing.T) {
	u, _ := url.Parse("http://10.56.35.70/")
	got := z4ForwardErr(u, herdr.RemoteProxySettings{Enabled: true, Type: "http", Host: "127.0.0.1", Port: 7890}, io.EOF)
	if got != "Alma could not load 10.56.35.70 through the proxy 127.0.0.1:7890: EOF" {
		t.Fatal(got)
	}
	if got := z4ForwardErr(u, herdr.RemoteProxySettings{}, io.EOF); got != "Alma could not load 10.56.35.70: EOF" {
		t.Fatal(got)
	}
}
