//go:build contract

// Helpers for the memories / channels / settings / proxy / misc contract
// tests: settings patches that also undo keys which did not exist before,
// a loopback-only HTTP proxy (so routes that reach the internet can be
// exercised without leaving the machine), the server's sandbox HOME, and
// SSE parsing.
package contract

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// ctPatchSettingsUndo applies patch via PUT /api/settings (which deep-merges)
// and, when the test ends, puts back every touched key: a key that did not
// exist before is set to null, a nested object is restored key by key.
func ctPatchSettingsUndo(t *testing.T, c *ctClient, patch map[string]any) map[string]any {
	t.Helper()
	before := c.get("/api/settings").Want(200).Obj()
	restore := undoPatch(before, patch)
	t.Cleanup(func() { c.put("/api/settings", restore) })
	return c.put("/api/settings", patch).Want(200).Obj()
}

func undoPatch(before map[string]any, patch map[string]any) map[string]any {
	out := map[string]any{}
	for k, pv := range patch {
		bv, ok := before[k]
		if !ok {
			out[k] = nil
			continue
		}
		bm, bIsMap := bv.(map[string]any)
		pm, pIsMap := pv.(map[string]any)
		if bIsMap && pIsMap {
			out[k] = undoPatch(bm, pm)
			continue
		}
		out[k] = bv
	}
	return out
}

// ctSandboxHome returns the server's HOME (from GET /api/fs/browse), and
// skips the test unless it is a temporary directory: tests that write
// files there must never touch a real user's home.
func ctSandboxHome(t *testing.T, c *ctClient) string {
	t.Helper()
	home := str(c.get("/api/fs/browse").Want(200).Obj()["home"])
	tmp := filepath.Clean(os.TempDir())
	if home == "" || !(strings.HasPrefix(home, tmp+string(filepath.Separator)) || strings.HasPrefix(home, "/tmp/") || strings.HasPrefix(home, "/private/")) {
		t.Skipf("server HOME %q is not a sandbox under %s", home, tmp)
	}
	return home
}

// ctClosedPort returns a loopback port nothing listens on.
func ctClosedPort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	return port
}

// ctFakeProxy is an HTTP proxy that only reaches loopback: CONNECT and
// absolute-URI requests to 127.0.0.1/localhost are relayed, everything else
// is refused with 403. It records every target it was asked for.
type ctFakeProxy struct {
	Port    int
	srv     *http.Server
	mu      sync.Mutex
	targets []string
}

func ctStartFakeProxy(t *testing.T) *ctFakeProxy {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := &ctFakeProxy{Port: l.Addr().(*net.TCPAddr).Port}
	p.srv = &http.Server{Handler: http.HandlerFunc(p.serve), ReadHeaderTimeout: 10 * time.Second}
	go p.srv.Serve(l)
	t.Cleanup(func() { p.srv.Close() })
	return p
}

func isLoopbackHostPort(hp string) bool {
	h, _, err := net.SplitHostPort(hp)
	if err != nil {
		h = hp
	}
	return h == "127.0.0.1" || h == "localhost" || h == "::1"
}

func (p *ctFakeProxy) record(target string) {
	p.mu.Lock()
	p.targets = append(p.targets, target)
	p.mu.Unlock()
}

// Targets returns the host:port (CONNECT) or URLs (plain requests) asked for.
func (p *ctFakeProxy) Targets() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.targets...)
}

func (p *ctFakeProxy) asked(substr string) bool {
	for _, x := range p.Targets() {
		if strings.Contains(x, substr) {
			return true
		}
	}
	return false
}

func (p *ctFakeProxy) serve(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodConnect {
		p.record(r.Host)
		if !isLoopbackHostPort(r.Host) {
			http.Error(w, "ct proxy: refused", http.StatusForbidden)
			return
		}
		up, err := net.DialTimeout("tcp", r.Host, 5*time.Second)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		hj, ok := w.(http.Hijacker)
		if !ok {
			up.Close()
			http.Error(w, "no hijack", http.StatusInternalServerError)
			return
		}
		conn, buf, err := hj.Hijack()
		if err != nil {
			up.Close()
			return
		}
		conn.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n"))
		go func() {
			if buf.Reader.Buffered() > 0 {
				b, _ := buf.Reader.Peek(buf.Reader.Buffered())
				up.Write(b)
			}
			io.Copy(up, conn)
			up.Close()
		}()
		io.Copy(conn, up)
		conn.Close()
		return
	}
	p.record(r.URL.String())
	if !r.URL.IsAbs() || !isLoopbackHostPort(r.URL.Host) {
		http.Error(w, "ct proxy: refused", http.StatusForbidden)
		return
	}
	out, err := http.NewRequest(r.Method, r.URL.String(), r.Body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	out.Header = r.Header.Clone()
	out.Header.Del("Proxy-Connection")
	resp, err := http.DefaultTransport.RoundTrip(out)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	for k, vs := range resp.Header {
		w.Header()[k] = vs
	}
	w.WriteHeader(resp.StatusCode)
	io.Copy(w, resp.Body)
}

// ctUseFakeProxy points the server's network.proxy at p (no retries) for
// the rest of the test, and checks the setting took.
func ctUseFakeProxy(t *testing.T, c *ctClient, p *ctFakeProxy) {
	t.Helper()
	got := ctPatchSettingsUndo(t, c, map[string]any{"network": map[string]any{
		"proxy":         map[string]any{"enabled": true, "type": "http", "host": "127.0.0.1", "port": float64(p.Port)},
		"retryAttempts": 0.0,
	}})
	if dig(got, "network", "proxy", "enabled") != true || dig(got, "network", "proxy", "port") != float64(p.Port) {
		t.Fatalf("network.proxy not applied: %v", got["network"])
	}
}

// sseData returns the JSON objects of an SSE body's `data:` lines.
func sseData(t *testing.T, body []byte) []map[string]any {
	t.Helper()
	var out []map[string]any
	sc := bufio.NewScanner(bytes.NewReader(body))
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		d := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if d == "" || d == "[DONE]" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(d), &m); err != nil {
			t.Fatalf("SSE data is not JSON: %q", d)
		}
		out = append(out, m)
	}
	return out
}

// ctLoopbackURL is an http URL on 127.0.0.1 for a port.
func ctLoopbackURL(port int) string { return "http://127.0.0.1:" + strconv.Itoa(port) }

// errContains fails unless the response object's "error" contains substr.
func errContains(t *testing.T, r *ctResp, substr string) {
	t.Helper()
	if e := str(r.Obj()["error"]); !strings.Contains(e, substr) {
		t.Fatalf("%s: error %q, want it to contain %q", r.what, e, substr)
	}
}
