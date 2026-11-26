//go:build contract

package contract

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// TestCtRTPushHandover: a threads-rt call Go pushes on the threads bridge
// while a lazy Node is waking waits for the WebSocket handovers first, as
// a call over HTTP does (the bridge's Addr). Without that wait, inject-
// added's message_added (Node's broadcastToClients on /ws/memory) went out
// once the threads bridge was in Node's client set but before /ws/memory's
// upstream was, and the /ws/memory client Go took while Node was idle never
// got it.
//
// A fresh lazy server, run alone: clients on /ws/threads, /ws/memory,
// /ws/skills and /ws/mcp-resources while Node is idle; a /ws/settings
// client then wakes Node (its channel has no idle mode) while
// inject-test-message calls are sent every few milliseconds, each on its
// own, until Node has taken /ws/memory's upstream. Every row's
// message_added must reach /ws/memory, and Node takes no pushed
// inject-added before that upstream:
//
//	ALMA_GO_LAZY_NODE=1 ALMA_CT_LAZY_FRESH=1 CT_RUN='^TestCtRTPushHandover$' sh server-go/scripts/contract.sh go
func TestCtRTPushHandover(t *testing.T) {
	logPath := os.Getenv("ALMA_CT_SERVER_LOG")
	if os.Getenv("ALMA_CT_SERVER") != "go" || os.Getenv("ALMA_GO_LAZY_NODE") != "1" || os.Getenv("ALMA_CT_LAZY_FRESH") != "1" || logPath == "" {
		t.Skip("lazy Node: go mode with ALMA_GO_LAZY_NODE=1 ALMA_CT_LAZY_FRESH=1, on a fresh server, only")
	}
	c := newClient(t)
	var tids []string
	for i := 0; i < 3; i++ {
		tids = append(tids, str(ctThread(t, c, nil)["id"]))
	}
	mem := wsDial(t, "/ws/memory")
	wsDial(t, "/ws/threads")
	wsDial(t, "/ws/skills")
	wsDial(t, "/ws/mcp-resources")
	mark := mem.mark()
	g21NoNode(t, logPath, "the clients Go takes while Node is idle")
	readLog := func() string { b, _ := os.ReadFile(logPath); return string(b) }
	const memoryUp = "Memory sync client connected"

	var mu sync.Mutex
	var ids, failed []string
	var wg sync.WaitGroup
	hc := &http.Client{Timeout: 60 * time.Second}
	inject := func(i int) {
		defer wg.Done()
		tid := tids[i%len(tids)]
		body, _ := json.Marshal(map[string]any{"role": "assistant", "parts": []any{
			map[string]any{"type": "text", "text": "ct-rtpush " + itoa(i)},
		}})
		resp, err := hc.Post(ctBase+"/api/threads/"+esc(tid)+"/inject-test-message", "application/json", bytes.NewReader(body))
		mu.Lock()
		defer mu.Unlock()
		if err != nil {
			failed = append(failed, err.Error())
			return
		}
		defer resp.Body.Close()
		var r map[string]any
		if resp.StatusCode != 200 || json.NewDecoder(resp.Body).Decode(&r) != nil || str(r["messageId"]) == "" {
			failed = append(failed, "inject "+itoa(i)+": status "+itoa(resp.StatusCode))
			return
		}
		ids = append(ids, str(r["messageId"]))
	}

	// The wake: a /ws/settings client (its dial waits for Node's upstream).
	settingsUp := make(chan error, 1)
	go func() {
		u := "ws" + strings.TrimPrefix(ctBase, "http") + "/ws/settings"
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		conn, _, err := websocket.Dial(ctx, u, nil)
		if err == nil {
			t.Cleanup(func() { conn.CloseNow() })
		}
		settingsUp <- err
	}()
	start := time.Now()
	n := 0
	for !strings.Contains(readLog(), memoryUp) {
		if time.Since(start) > 45*time.Second {
			t.Fatalf("Node did not take /ws/memory's upstream in 45s")
		}
		wg.Add(1)
		go inject(n)
		n++
		time.Sleep(4 * time.Millisecond)
	}
	// A few more right after the handover.
	for k := 0; k < 20; k++ {
		wg.Add(1)
		go inject(n)
		n++
		time.Sleep(4 * time.Millisecond)
	}
	wg.Wait()
	if err := <-settingsUp; err != nil {
		t.Fatalf("dial /ws/settings: %v", err)
	}
	if len(failed) > 0 {
		t.Fatalf("%d of %d inject calls failed: %v", len(failed), n, failed[:min(len(failed), 5)])
	}
	t.Logf("%d inject calls in %s, from the wake to /ws/memory's upstream and a little after", n, time.Since(start).Round(time.Millisecond))

	// Every row's message_added on /ws/memory.
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	end := time.Now().Add(10 * time.Second)
	for {
		for _, raw := range mem.rawSince(mark) {
			var m map[string]any
			if json.Unmarshal([]byte(raw), &m) != nil || m["type"] != "message_added" {
				continue
			}
			delete(want, str(dig(m, "data", "id")))
		}
		if len(want) == 0 || time.Now().After(end) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if len(want) > 0 {
		var lost []string
		for id := range want {
			lost = append(lost, id)
		}
		t.Errorf("%d of %d rows' message_added never reached /ws/memory (e.g. %v)", len(lost), len(ids), lost[:min(len(lost), 5)])
	}

	// Node took no pushed inject-added before /ws/memory's upstream.
	l := readLog()
	if i, j := strings.Index(l, "threads-rt inject-added pushed by Go"), strings.Index(l, memoryUp); i >= 0 && i < j {
		t.Errorf("Node took a pushed inject-added before /ws/memory's upstream:\n%.600s", l[i:])
	}
}
