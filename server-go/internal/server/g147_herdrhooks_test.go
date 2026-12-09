package server

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/alma/server-go/internal/chromerelay"
	"github.com/yetone/alma/server-go/internal/computeruse"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// G147: herdr open-url's hooks with herdr on Go: the window list from the
// screen helper, a page in Chrome through Node (where /ws/chrome keeps
// the tabs it opened).
func TestG147HerdrHooks(t *testing.T) {
	s := &Server{}
	// No driver, or the helper's state with no helper: null.
	if got, err := s.herdrScreenWindows(); got != nil || err != nil {
		t.Fatal(got, err)
	}
	s.cuDriver = &computeruse.Driver{GOOS: "darwin", Daemon: func(context.Context, bool) (nodebridge.CUDaemon, error) {
		return nodebridge.CUDaemon{}, nil
	}}
	if got, err := s.herdrScreenWindows(); got != nil || err != nil {
		t.Fatal(got, err)
	}
	// No Node bridge: not connected.
	if tab, ok, err := s.herdrChromeOpen("https://a.test/"); tab != nil || ok || err != nil {
		t.Fatal(tab, ok, err)
	}

	var mu sync.Mutex
	var asked []string
	answer := `{"connected":false}`
	node := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		asked = append(asked, r.URL.Path+" "+r.Header.Get(nodebridge.SecretHeader)+" "+string(b))
		a := answer
		mu.Unlock()
		if strings.HasPrefix(a, "HTTP ") {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		io.WriteString(w, a)
	}))
	t.Cleanup(node.Close)
	host := strings.TrimPrefix(node.URL, "http://")
	s.Bridge = nodebridge.New(func() string { return host }, "s")
	set := func(a string) {
		mu.Lock()
		answer = a
		mu.Unlock()
	}
	nAsked := func() int {
		mu.Lock()
		defer mu.Unlock()
		return len(asked)
	}

	if tab, ok, err := s.herdrChromeOpen("https://a.test/"); tab != nil || ok || err != nil {
		t.Fatal(tab, ok, err)
	}
	set(`{"connected":true,"tabId":12}`)
	if tab, ok, err := s.herdrChromeOpen("https://a.test/"); tab != float64(12) || !ok || err != nil {
		t.Fatal(tab, ok, err)
	}
	set(`{"error":"Chrome did not open a tab"}`)
	if _, ok, err := s.herdrChromeOpen("https://a.test/"); ok || err == nil || err.Error() != "Chrome did not open a tab" {
		t.Fatal(ok, err)
	}
	set("HTTP 500")
	if _, ok, err := s.herdrChromeOpen("https://a.test/"); ok || err == nil {
		t.Fatal(ok, err)
	}
	mu.Lock()
	first := asked[0]
	mu.Unlock()
	if first != `/__alma_go/herdr-chrome-open s {"url":"https://a.test/"}` {
		t.Fatal(first)
	}

	// The relay's socket on Go, with no extension connected: Node is not asked.
	s.Chrome = chromerelay.New(chromerelay.Config{Logf: func(string, ...any) {}})
	t.Cleanup(s.Chrome.Close)
	n := nAsked()
	set(`{"connected":true,"tabId":12}`)
	if tab, ok, err := s.herdrChromeOpen("https://a.test/"); tab != nil || ok || err != nil {
		t.Fatal(tab, ok, err)
	}
	if nAsked() != n {
		t.Fatal("asked Node")
	}

	// Node down: an error (open-url opens the page the usual way).
	s.Chrome = nil
	s.Bridge = nodebridge.New(func() string { return "" }, "s")
	if _, ok, err := s.herdrChromeOpen("https://a.test/"); ok || err == nil {
		t.Fatal(ok, err)
	}
}

// The hooks are herdr on Go's, and Node's side is as ported.
func TestG147HerdrHooksNodeSource(t *testing.T) {
	src, err := os.ReadFile("g136_herdrgo.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"hub.Windows = s.herdrScreenWindows", "hub.ChromeOpen = s.herdrChromeOpen"} {
		if !strings.Contains(string(src), want) {
			t.Fatalf("g136_herdrgo.go lost %q", want)
		}
	}
	for file, wants := range map[string][]string{
		"herdr/index.ts": {
			"return computerUseManager.isAvailable() ? (await computerUseManager.screenWindows({ icons: false, thumb_width: 0 })).windows : null;",
			"    if (!chromeRelayManager.isConnected()) return null;\n    const { openChromeTab } = await import('../chrome-live');\n    return { tabId: await openChromeTab(chromeRelayManager, url) };",
			"chromeOpen: chromeOpenHere,",
		},
		"tools/computerUseManager.ts": {"return this.call('screen_windows', args, 8000)"},
		"server.ts":                   {"registerHerdrChromeOpenGoBridge(this.app, authorized);"},
	} {
		src, err := os.ReadFile(filepath.Join("..", "..", "..", "electron", file))
		if err != nil {
			t.Skip(err)
		}
		for _, want := range wants {
			if !strings.Contains(string(src), want) {
				t.Fatalf("%s lost %q", file, want)
			}
		}
	}
}
