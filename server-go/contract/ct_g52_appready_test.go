//go:build contract

package contract

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestCtG52AppReady: hooks.json's app.ready rules run once per launch, in
// order, as hooksManager runs them: a command that exits 2 ends its rule,
// a disabled one is skipped, a matcher that does not match "" leaves its
// rule out, and each command reads {hook, input: {version}, matcher: ""}
// on stdin with ALMA_HOOK=true. The Go server runs them itself (G52): a
// lazy launch leaves Node down, an eager one does not run them twice. With
// ALMA_NODE_APP_READY=1 they wake Node at boot and Node runs them, as the
// node server does. Run alone, with contract.sh's seed:
//
//	CT_G52_APPREADY=1 [ALMA_GO_LAZY_NODE=1 ALMA_CT_LAZY_FRESH=1] CT_RUN='^TestCtG52AppReady$' sh server-go/scripts/contract.sh go|node
func TestCtG52AppReady(t *testing.T) {
	if os.Getenv("CT_G52_APPREADY") != "1" {
		t.Skip("needs contract.sh's CT_G52_APPREADY=1 seed")
	}
	logPath := os.Getenv("ALMA_CT_SERVER_LOG")
	data := os.Getenv("ALMA_CT_DATA")
	if logPath == "" || data == "" {
		t.Skip("needs the server's log and data dir")
	}
	home := filepath.Dir(data)
	c := newClient(t)
	c.get("/api/health").Want(200)
	serverLog := func() string {
		b, _ := os.ReadFile(logPath)
		return string(b)
	}
	runLog := func() string {
		b, _ := os.ReadFile(filepath.Join(home, "ct-g52.log"))
		return string(b)
	}
	const want = "a true\nr2\n"
	eventually(t, 40*time.Second, "the app.ready commands", func() bool { return runLog() == want })
	in, err := os.ReadFile(filepath.Join(home, "ct-g52.in"))
	if err != nil {
		t.Fatal(err)
	}
	if s := string(in); !strings.HasPrefix(s, `{"hook":"app.ready","input":{"version":"`) || !strings.HasSuffix(s, `"},"matcher":""}`) {
		t.Fatalf("stdin %q", s)
	}
	goMode := os.Getenv("ALMA_CT_SERVER") == "go"
	nodeOwns := !goMode || os.Getenv("ALMA_NODE_APP_READY") == "1"
	lazy := goMode && os.Getenv("ALMA_GO_LAZY_NODE") == "1"
	l := serverLog()
	if !strings.Contains(l, "ct-g52 stderr") {
		t.Fatalf("the command's stderr is not logged")
	}
	if goMode && strings.Contains(l, "[Hooks] app.ready: running 2 hooks.json rule(s) from Go") == nodeOwns {
		t.Fatalf("Go ran the rules: %v, want %v", !nodeOwns, !nodeOwns)
	}
	switch {
	case lazy && !nodeOwns:
		time.Sleep(5 * time.Second)
		g21NoNode(t, logPath, "app.ready")
	case lazy:
		if !strings.Contains(l, "[GoLazy] wake boot: hooks.json app.ready") {
			t.Fatalf("kill switch: no app.ready boot wake")
		}
	default:
		// Node is up: app.ready has fired there too; the rules ran once.
		eventually(t, 40*time.Second, "Node", func() bool { return strings.Contains(serverLog(), "Node server started") || !goMode })
		time.Sleep(8 * time.Second)
	}
	if got := runLog(); got != want {
		t.Fatalf("ran %q, want %q once", got, want)
	}
}
