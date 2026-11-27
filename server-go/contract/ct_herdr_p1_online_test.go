//go:build contract

package contract

import (
	"bufio"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestCtHerdrOnline (herdr P1b): herdr that comes up after the boot. Node's
// hub finds it within its idle poll (10 s with no socket); a fresh lazy go
// server leaves Node down until then and Go's watcher wakes it with
// "herdr online", after which Node's hub has herdr online. The herdr is a
// fake on the sandbox's ~/.config/herdr/herdr.sock. Run alone, per mode:
//
//	CT_HERDR_ONLINE=1 CT_RUN='^TestCtHerdrOnline$' sh server-go/scripts/contract.sh node
//	CT_HERDR_ONLINE=1 ALMA_GO_LAZY_NODE=1 ALMA_CT_LAZY_FRESH=1 CT_RUN='^TestCtHerdrOnline$' sh server-go/scripts/contract.sh go
func TestCtHerdrOnline(t *testing.T) {
	if os.Getenv("CT_HERDR_ONLINE") != "1" || os.Getenv("ALMA_CT_DATA") == "" {
		t.Skip("run alone: CT_HERDR_ONLINE=1")
	}
	home := filepath.Dir(os.Getenv("ALMA_CT_DATA"))
	logPath := os.Getenv("ALMA_CT_SERVER_LOG")
	lazy := os.Getenv("ALMA_CT_SERVER") == "go" && os.Getenv("ALMA_GO_LAZY_NODE") == "1" && os.Getenv("ALMA_CT_LAZY_FRESH") == "1"
	c := newClient(t)
	c.get("/api/health").Want(200)
	serverLog := func() string { b, _ := os.ReadFile(logPath); return string(b) }
	if lazy {
		eventually(t, 20*time.Second, "lazy boot", func() bool { return strings.Contains(serverLog(), "[GoLazy] Node not started") })
		time.Sleep(3 * time.Second)
		g21NoNode(t, logPath, "herdr not up yet")
	}
	sock := filepath.Join(home, ".config", "herdr", "herdr.sock")
	fakeHerdrSocket(t, sock)
	if lazy {
		wake := ""
		eventually(t, 30*time.Second, "the herdr wake", func() bool {
			l := serverLog()
			i := strings.Index(l, "[GoLazy] wake ")
			if i < 0 {
				return false
			}
			wake = strings.TrimSpace(strings.SplitN(l[i+len("[GoLazy] wake "):], "\n", 2)[0])
			return true
		})
		if wake != "herdr online" {
			t.Fatalf("first wake %q, want herdr online", wake)
		}
	}
	eventually(t, 60*time.Second, "herdr online", func() bool {
		r := c.get("/api/herdr/info")
		return r.Status == 200 && dig(r.Obj(), "online") == true
	})
}

// fakeHerdrSocket answers herdr's socket API: an empty session, ping, and
// an event stream held open.
func fakeHerdrSocket(t *testing.T, sock string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(sock), 0o700); err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatalf("fake herdr at %s (%d bytes): %v", sock, len(sock), err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				r := bufio.NewReader(conn)
				for {
					line, err := r.ReadString('\n')
					if err != nil {
						return
					}
					var req struct {
						ID     any    `json:"id"`
						Method string `json:"method"`
					}
					_ = json.Unmarshal([]byte(line), &req)
					var result any = map[string]any{}
					switch req.Method {
					case "session.snapshot":
						result = map[string]any{"snapshot": map[string]any{"version": "ct-fake", "workspaces": []any{}, "tabs": []any{}, "panes": []any{}, "layouts": []any{}}}
					case "ping":
						result = map[string]any{"version": "ct-fake"}
					}
					b, _ := json.Marshal(map[string]any{"id": req.ID, "result": result})
					if _, err := conn.Write(append(b, '\n')); err != nil {
						return
					}
					if req.Method != "events.subscribe" {
						return
					}
				}
			}()
		}
	}()
}
