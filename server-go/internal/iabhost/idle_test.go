package iabhost

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// cookTemplate is a template literal's cooked value (no substitutions).
func cookTemplate(t *testing.T, raw string) string {
	t.Helper()
	esc := map[byte]string{'\\': `\`, '`': "`", '$': "$", 'n': "\n", 't': "\t", 'r': "\r", '\'': "'", '"': `"`, '/': "/"}
	var b strings.Builder
	for i := 0; i < len(raw); i++ {
		if raw[i] == '$' && i+1 < len(raw) && raw[i+1] == '{' {
			t.Fatal("IAB_PAGE_ENGINE has a substitution: cook it some other way")
		}
		if raw[i] != '\\' {
			b.WriteByte(raw[i])
			continue
		}
		i++
		s, ok := esc[raw[i]]
		if !ok {
			t.Fatalf("escape \\%c in IAB_PAGE_ENGINE: extend cookTemplate", raw[i])
		}
		b.WriteString(s)
	}
	return b.String()
}

// TestPageEngineMatchesNode: the embedded engine is iabManager.ts's
// IAB_PAGE_ENGINE, and the welcome is Node's JSON.stringify of it.
func TestPageEngineMatchesNode(t *testing.T) {
	src, err := os.ReadFile("../../../electron/tools/iabManager.ts")
	if err != nil {
		t.Skipf("no Node source: %v", err)
	}
	const open = "export const IAB_PAGE_ENGINE = `"
	s := string(src)
	i := strings.Index(s, open)
	if i < 0 {
		t.Fatal("IAB_PAGE_ENGINE not found in iabManager.ts")
	}
	i += len(open)
	j := i
	for ; j < len(s) && s[j] != '`'; j++ {
		if s[j] == '\\' {
			j++
		}
	}
	if got := cookTemplate(t, s[i:j]); got != pageEngine {
		t.Fatal("server-go/internal/iabhost/iab_page_engine.js differs from IAB_PAGE_ENGINE in electron/tools/iabManager.ts: copy it over (cooked)")
	}
	w := Welcome()
	var m map[string]any
	if err := json.Unmarshal(w, &m); err != nil || m["engine"] != pageEngine || len(m) != 3 {
		t.Fatalf("welcome %.200s: %v", w, err)
	}
	if !strings.HasPrefix(string(w), `{"type":"welcome","version":1,"engine":"(() => {`) || strings.Contains(string(w), `\u003c`) {
		t.Fatalf("welcome %.200s", w)
	}
}

// idleRig is a rig whose Node is idle until ready is closed.
func idleRig(t *testing.T) (*rig, *atomic.Bool, chan struct{}, *atomic.Int32) {
	r := newRig(t, nil, true)
	var idle atomic.Bool
	idle.Store(true)
	ready := make(chan struct{})
	var waits atomic.Int32
	r.hub.cfg.Idle = idle.Load
	r.hub.cfg.WaitReady = func(context.Context) error {
		waits.Add(1)
		return errors.New("Node asked for")
	}
	r.hub.cfg.NodeReady = func(ctx context.Context) error {
		select {
		case <-ready:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return r, &idle, ready, &waits
}

func nodeConn(r *rig) *websocket.Conn {
	r.node.mu.Lock()
	defer r.node.mu.Unlock()
	return r.node.conn
}

// TestG23IdleHost: with Node idle the host gets Go's welcome and is served
// in full; when Node comes up the bridge attaches, Node is told the host's
// last targets and its WebRTC ready, and frames flow both ways from then.
func TestG23IdleHost(t *testing.T) {
	r, idle, ready, waits := idleRig(t)
	host := r.dial(HostPath, false)
	want(t, read(t, host), string(Welcome()))
	write(t, host, `{"type":"hello","targets":[{"workspaceId":"aw"}]}`)
	write(t, host, `{"type":"rtc_bridge","m":{"t":"ready","codecs":["h264"]}}`)
	write(t, host, `{"type":"rtc_bridge","m":{"t":"ice"}}`)
	write(t, host, `{"type":"response","id":"n9","status":200}`)
	write(t, host, `{"type":"targets","targets":[{"workspaceId":"w2"},{"workspaceId":"aw"}]}`)
	eventually(t, func() bool { return len(r.hub.Targets()) == 2 })

	// Go's routes and the phone relay need no Node.
	ch := make(chan int, 1)
	go func() {
		s, _ := r.hub.Request(context.Background(), "status", nil)
		ch <- s
	}()
	want(t, read(t, host), `{"type":"request","id":"r1","op":"status","body":{}}`)
	write(t, host, `{"type":"response","id":"r1","status":201}`)
	if s := <-ch; s != 201 {
		t.Fatal(s)
	}
	ph := r.dial(PhonePrefix+"t2", true)
	want(t, read(t, host), `{"type":"live_open","sid":"l1","threadId":"t2","workspaceId":"w2"}`)
	_ = ph
	if waits.Load() != 0 || nodeConn(r) != nil {
		t.Fatalf("Node waited for (%d) or dialed", waits.Load())
	}
	actx, acancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	r.hub.AwaitHandover(actx)
	waited := actx.Err()
	acancel()
	if waited == nil {
		t.Fatal("AwaitHandover returned before the bridge attached")
	}

	// Node comes up: the bridge attaches with the replay.
	idle.Store(false)
	close(ready)
	r.hub.AwaitHandover(context.Background())
	eventually(t, func() bool { return len(r.node.frames()) == 2 })
	f := r.node.frames()
	want(t, f[0], `{"type":"targets","targets":[{"workspaceId":"w2"},{"workspaceId":"aw"}]}`)
	want(t, f[1], `{"type":"rtc_bridge","m":{"t":"ready","codecs":["h264"]}}`)
	write(t, host, `{"type":"rtc_bridge","m":{"t":"ice","n":2}}`)
	eventually(t, func() bool { return len(r.node.frames()) == 3 })
	want(t, r.node.frames()[2], `{"type":"rtc_bridge","m":{"t":"ice","n":2}}`)
	// Node's welcome stays with Node; its later frames come down.
	_ = nodeConn(r).Write(context.Background(), websocket.MessageText, []byte(`{"type":"request","id":"n1","op":"herdr-computers","body":{}}`))
	want(t, read(t, host), `{"type":"request","id":"n1","op":"herdr-computers","body":{}}`)
	write(t, host, `{"type":"response","id":"n1","status":200}`)
	eventually(t, func() bool { return len(r.node.frames()) == 4 })
	// Node goes away: the host is told to dial again.
	nodeConn(r).Close(websocket.StatusGoingAway, "")
	if code, _ := closeStatus(t, host); code != websocket.StatusServiceRestart {
		t.Fatal(code)
	}
	eventually(t, func() bool { return !r.hub.Connected() })
}

// TestG23IdleHostGoneFirst: a host that leaves before Node is up never
// gets a bridge, and AwaitHandover does not wait for it.
func TestG23IdleHostGoneFirst(t *testing.T) {
	r, idle, ready, _ := idleRig(t)
	host := r.dial(HostPath, false)
	read(t, host)
	eventually(t, r.hub.Connected)
	host.Close(websocket.StatusNormalClosure, "")
	eventually(t, func() bool { return !r.hub.Connected() })
	r.hub.AwaitHandover(context.Background())
	idle.Store(false)
	close(ready)
	time.Sleep(100 * time.Millisecond)
	if nodeConn(r) != nil {
		t.Fatal("bridge dialed for a gone host")
	}
}

// TestG23IdleHostReplaced: a newer idle host replaces one waiting for
// Node; only the newer one is bridged.
func TestG23IdleHostReplaced(t *testing.T) {
	r, idle, ready, _ := idleRig(t)
	h1 := r.dial(HostPath, false)
	read(t, h1)
	write(t, h1, `{"type":"hello","targets":[{"workspaceId":"one"}]}`)
	eventually(t, func() bool { return len(r.hub.Targets()) == 1 })
	h2 := r.dial(HostPath, false)
	if code, _ := closeStatus(t, h1); code != 4000 {
		t.Fatal(code)
	}
	read(t, h2)
	write(t, h2, `{"type":"hello","targets":[{"workspaceId":"two"}]}`)
	eventually(t, func() bool { return len(r.hub.Targets()) == 1 })
	idle.Store(false)
	close(ready)
	r.hub.AwaitHandover(context.Background())
	eventually(t, func() bool { return len(r.node.frames()) == 1 })
	want(t, r.node.frames()[0], `{"type":"hello","targets":[{"workspaceId":"two"}]}`)
}

// TestG23NotIdleWaits: with Node not idle (or the kill switch) the host
// waits for Node as before.
func TestG23NotIdleWaits(t *testing.T) {
	r, idle, _, waits := idleRig(t)
	idle.Store(false)
	_, resp, err := websocket.Dial(context.Background(), "ws"+strings.TrimPrefix(r.srv.URL, "http")+HostPath, nil)
	if err == nil || resp == nil || resp.StatusCode != http.StatusServiceUnavailable || waits.Load() != 1 {
		t.Fatal(err, resp, waits.Load())
	}
}
