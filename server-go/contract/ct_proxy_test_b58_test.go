//go:build contract

package contract

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestCtProxyTestB58 runs POST /api/settings/test-proxy (B58) through a
// loopback-only fake proxy against a local target: the answers and the
// targets the proxy was asked for. The country lookup (api.country.is)
// and the default test URL are refused by the proxy, so nothing leaves
// the machine. Node, Go, go-proxy and TURNS share one golden.
func TestCtProxyTestB58(t *testing.T) {
	c := newClient(t)
	px := ctStartFakeProxy(t)
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ip":
			w.Write([]byte(" \xef\xbb\xbf198.51.100.4\n"))
		case "/bom":
			w.Write([]byte("\xef\xbb\xbf 198.51.100.5 "))
		case "/empty":
		case "/503":
			w.WriteHeader(503)
			w.Write([]byte("down"))
		case "/204":
			w.WriteHeader(204)
		case "/redir":
			http.Redirect(w, r, "/ip", http.StatusFound)
		case "/slow":
			time.Sleep(1500 * time.Millisecond)
			w.Write([]byte("late"))
		default:
			w.WriteHeader(404)
		}
	}))
	defer target.Close()
	tport := strings.TrimPrefix(target.URL, "http://127.0.0.1:")
	closed := ctClosedPort(t)
	n := newB22Norm()
	n.sub(target.URL, "<target>")
	n.sub("127.0.0.1:"+tport, "<target-host>")
	n.sub(":"+strconv.Itoa(px.Port), ":<proxy-port>")
	n.sub(":"+strconv.Itoa(closed), ":<closed>")
	lat := regexp.MustCompile(`"latencyMs":\d+`)

	proxy := func(extra map[string]any) map[string]any {
		p := map[string]any{"enabled": true, "host": "127.0.0.1", "port": px.Port}
		for k, v := range extra {
			p[k] = v
		}
		return p
	}
	var lines []string
	seen := 0
	step := func(name string, body any) {
		t.Helper()
		r := c.post("/api/settings/test-proxy", body)
		s := lat.ReplaceAllString(n.str(string(r.Body)), `"latencyMs":<n>`)
		all := px.Targets()
		asked := strings.Join(all[seen:], " ")
		seen = len(all)
		lines = append(lines, name+": "+strconv.Itoa(r.Status)+" "+strings.TrimSpace(s)+" | "+n.str(asked))
	}

	step("empty body", map[string]any{})
	step("disabled", map[string]any{"proxy": map[string]any{"enabled": false, "host": "127.0.0.1", "port": 1}})
	step("not an object", map[string]any{"proxy": "x"})
	step("no host", map[string]any{"proxy": map[string]any{"enabled": true}})
	step("ok", map[string]any{"proxy": proxy(nil), "url": target.URL + "/ip"})
	step("ok string port", map[string]any{"proxy": proxy(map[string]any{"port": strconv.Itoa(px.Port)}), "url": target.URL + "/bom"})
	step("redirect", map[string]any{"proxy": proxy(nil), "url": target.URL + "/redir"})
	step("empty ip", map[string]any{"proxy": proxy(nil), "url": target.URL + "/empty"})
	step("204", map[string]any{"proxy": proxy(nil), "url": target.URL + "/204"})
	step("503", map[string]any{"proxy": proxy(nil), "url": target.URL + "/503"})
	step("404", map[string]any{"proxy": proxy(nil), "url": target.URL + "/nope"})
	step("timeout", map[string]any{"proxy": proxy(nil), "url": target.URL + "/slow", "timeoutMs": 300})
	step("default url (refused)", map[string]any{"proxy": proxy(nil)})
	step("closed proxy", map[string]any{"proxy": proxy(map[string]any{"port": closed}), "url": target.URL + "/ip"})
	step("https proxy, plain server", map[string]any{"proxy": proxy(map[string]any{"type": "https"}), "url": target.URL + "/ip"})
	step("socks5, http server", map[string]any{"proxy": proxy(map[string]any{"type": "socks5"}), "url": target.URL + "/ip"})
	step("with auth", map[string]any{"proxy": proxy(map[string]any{"username": "u", "password": "p w"}), "url": target.URL + "/ip"})
	step("https target via proxy", map[string]any{"proxy": proxy(nil), "url": "https://127.0.0.1:" + tport + "/ip", "timeoutMs": 3000})
	goldenCompare(t, "proxy_test_b58.golden", lines)
}
