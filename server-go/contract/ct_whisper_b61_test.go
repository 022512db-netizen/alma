//go:build contract

package contract

import (
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// b61HoldProxy answers CONNECT to anything but loopback only once released,
// and then with a 403: a download through it starts, stays in progress
// until the test lets go, and never reaches the real host.
type b61HoldProxy struct {
	port    int
	release chan struct{}
	once    sync.Once
	mu      sync.Mutex
	targets []string
}

func b61StartHoldProxy(t *testing.T) *b61HoldProxy {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := &b61HoldProxy{port: l.Addr().(*net.TCPAddr).Port, release: make(chan struct{})}
	srv := &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		p.targets = append(p.targets, r.Method+" "+r.Host)
		p.mu.Unlock()
		select {
		case <-p.release:
		case <-r.Context().Done():
			return
		case <-time.After(30 * time.Second):
		}
		http.Error(w, "ct proxy: refused", http.StatusForbidden)
	})}
	go srv.Serve(l)
	t.Cleanup(func() { p.letGo(); srv.Close() })
	return p
}

func (p *b61HoldProxy) letGo() { p.once.Do(func() { close(p.release) }) }

func (p *b61HoldProxy) seen() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.targets...)
}

// TestCtWhisperB61 covers the whisper model routes (B61) end to end:
// the listing of seeded files, the id checks, a download held at the
// proxy (in progress, started twice, cancelled by delete), one the proxy
// refuses on huggingface.co and then on its mirror (listed as failed),
// and delete. Node, Go, go-proxy and TURNS share one golden.
func TestCtWhisperB61(t *testing.T) {
	c := newClient(t)
	sandbox := b33Sandbox(t)
	dir := str(c.get("/api/whisper/models").Want(200).Obj()["modelsDir"])
	if !strings.HasPrefix(dir, sandbox+string(filepath.Separator)) {
		t.Skipf("models dir %s is not under the sandbox %s", dir, sandbox)
	}
	px := b61StartHoldProxy(t)
	ctPatchSettingsUndo(t, c, map[string]any{"network": map[string]any{
		"proxy":         map[string]any{"enabled": true, "type": "http", "host": "127.0.0.1", "port": float64(px.port)},
		"retryAttempts": 0.0,
	}})
	n := newB22Norm()
	n.sub(dir, "<dir>")
	var lines []string
	// A failed download's message is the fetch error's own text (Node's
	// undici and Go's transport word a refused CONNECT differently).
	failMsg := regexp.MustCompile(`("failedModels":\{"small":)"(?:[^"\\]|\\.)*"`)
	add := func(name string, r *ctResp) {
		body := failMsg.ReplaceAllString(strings.TrimSpace(n.str(string(r.Body))), `$1"<err>"`)
		lines = append(lines, name+": "+strconv.Itoa(r.Status)+" "+body)
	}
	downloading := func() map[string]any {
		var m map[string]any
		json.Unmarshal(c.get("/api/whisper/models").Want(200).Body, &m)
		d, _ := m["downloadingModels"].(map[string]any)
		return d
	}

	for _, f := range []string{"ggml-base.en.bin", "ggml-x.bin.bin", "ggml-.bin", "notes.txt", "ggml-tiny.bin.tmp"} {
		ctTempFile(t, filepath.Join(dir, f), []byte("ct fake model"))
	}
	add("list", c.get("/api/whisper/models"))
	for _, bad := range []string{"huge", "base.EN", "..%2Fx"} {
		add("download "+bad, c.post("/api/whisper/models/"+bad+"/download", map[string]any{}))
	}
	add("download existing", c.post("/api/whisper/models/base.en/download", map[string]any{}))

	add("download tiny", c.post("/api/whisper/models/tiny/download", map[string]any{}))
	eventually(t, 10*time.Second, "the proxy to be asked", func() bool { return len(px.seen()) > 0 })
	add("list while downloading", c.get("/api/whisper/models"))
	add("download tiny again", c.post("/api/whisper/models/tiny/download", map[string]any{}))
	add("delete tiny (in progress)", c.del("/api/whisper/models/tiny"))
	add("list after delete", c.get("/api/whisper/models"))

	add("download small", c.post("/api/whisper/models/small/download", map[string]any{}))
	eventually(t, 10*time.Second, "small to be asked for", func() bool { return len(px.seen()) > 1 })
	px.letGo()
	eventually(t, 15*time.Second, "the refused download to end", func() bool { _, busy := downloading()["small"]; return !busy })
	if _, err := os.Stat(filepath.Join(dir, "ggml-small.bin")); err == nil {
		t.Fatal("a refused download left a model")
	}
	if _, err := os.Stat(filepath.Join(dir, "ggml-small.bin.tmp")); err == nil {
		t.Fatal("a refused download left its temp file")
	}
	lines = append(lines, "proxy asked: "+strings.Join(px.seen(), " | "))

	add("delete base.en", c.del("/api/whisper/models/base.en"))
	add("delete base.en again", c.del("/api/whisper/models/base.en"))
	add("delete unlisted id", c.del("/api/whisper/models/ct-none"))
	add("delete traversal", c.del("/api/whisper/models/..%2F..%2Fx"))
	add("delete dotdot", c.del("/api/whisper/models/%2E%2E"))
	add("list at end", c.get("/api/whisper/models"))
	goldenCompare(t, "whisper_b61.golden", lines)
}
