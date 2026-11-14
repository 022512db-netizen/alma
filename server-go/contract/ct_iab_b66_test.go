//go:build contract

package contract

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestCtIabHostB66 covers what B66 moved to Go: the host socket's welcome
// (the page engine, which is Node's in every mode), forwarded routes reached
// by an odd-cased path or HEAD, the thread → workspace mapping, and a
// phone's rtc_start answered with TURN servers from the relay (a local mock;
// the second rtc_start is served from the cache).
func TestCtIabHostB66(t *testing.T) {
	// route: WS /ws/iab-host
	// route: WS /ws/iab/:rest
	// route: GET /api/iab/host
	// route: POST /api/iab/click
	// route: GET /api/iab/status
	c := newClient(t)
	iabNoHost(t, c)
	var lines []string

	var mu sync.Mutex
	var turnCalls []string
	relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/turn" {
			http.NotFound(w, r)
			return
		}
		mu.Lock()
		turnCalls = append(turnCalls, r.Method+" auth="+strconv.FormatBool(r.Header.Get("Authorization") != ""))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"iceServers":[{"urls":["turn:ct.example:3478"],"username":"u","credential":"p"},{"urls":""},"x"],"ttl":600}`)
	}))
	defer relay.Close()
	before, _ := c.get("/api/settings").Want(200).Obj()["mobileRelay"].(map[string]any)
	cur := map[string]any{}
	for k, v := range before {
		cur[k] = v
	}
	cur["serverUrl"] = relay.URL + "/"
	c.put("/api/settings", map[string]any{"mobileRelay": cur}).Want(200)
	t.Cleanup(func() {
		restore := map[string]any{}
		for k, v := range before {
			restore[k] = v
		}
		if _, ok := restore["serverUrl"]; !ok {
			restore["serverUrl"] = ""
		}
		c.put("/api/settings", map[string]any{"mobileRelay": restore})
	})

	wsID, threadID := iabWorkspaceThread(t, c)
	h := iabHost(t, c, nil, 0)
	welcome := h.p.waitMsg(5*time.Second, "welcome", func(m map[string]any) bool { return m["type"] == "welcome" })
	engine := str(welcome["engine"])
	sum := sha256.Sum256([]byte(engine))
	t.Logf("engine: %d bytes, sha256 %s", len(engine), hex.EncodeToString(sum[:]))
	lines = append(lines, fmt.Sprintf("welcome: version=%v engine=%v", welcome["version"], len(engine) > 1000))

	add := func(name string, r *ctResp) {
		lines = append(lines, name+": "+strconv.Itoa(r.Status)+" "+strings.ReplaceAll(strings.TrimSpace(string(r.Body)), threadID, "<thread>"))
	}
	add("mixed case", c.post("/API/IAB/click", map[string]any{"selector": "#a"}))
	r := c.do("HEAD", "/api/iab/status", nil)
	lines = append(lines, "head: "+strconv.Itoa(r.Status)+" body="+strconv.Itoa(len(r.Body)))
	st := h.requests("status")
	if len(st) == 0 {
		t.Fatal("HEAD did not reach the host")
	}
	lines = append(lines, fmt.Sprintf("head reached host: %d body=%v", len(st), st[len(st)-1]["body"]))
	add("thread, no target", c.post("/api/iab/click", map[string]any{"thread": threadID, "selector": "#b"}))
	h.p.send(map[string]any{"type": "targets", "targets": []any{map[string]any{"workspaceId": wsID, "id": "t1"}, map[string]any{"id": "no-ws"}}})
	eventually(t, 5*time.Second, "one target", func() bool {
		ts, _ := c.get("/api/iab/host").Want(200).Obj()["targets"].([]any)
		return len(ts) == 1
	})
	got := c.post("/api/iab/click", map[string]any{"thread": threadID, "selector": "#c"}).Want(200).Obj()
	body, _ := got["body"].(map[string]any)
	lines = append(lines, fmt.Sprintf("thread with target: workspace mapped=%v thread kept=%v", body["workspace"] == wsID, body["thread"] == threadID))

	ph := peerDial(t, "/ws/iab/"+esc(threadID), nil)
	open := h.p.waitMsg(5*time.Second, "live_open", func(m map[string]any) bool { return m["type"] == "live_open" && m["threadId"] == threadID })
	sid := str(open["sid"])
	rtc := func(n int, relayOnly any) map[string]any {
		ph.send(map[string]any{"type": "rtc_start", "relayOnly": relayOnly})
		eventually(t, 10*time.Second, "rtc_start "+strconv.Itoa(n), func() bool {
			return len(h.p.received(func(m map[string]any) bool { return m["type"] == "live" && m["sid"] == sid && dig(m, "msg", "type") == "rtc_start" })) >= n
		})
		ms := h.p.received(func(m map[string]any) bool { return m["type"] == "live" && m["sid"] == sid && dig(m, "msg", "type") == "rtc_start" })
		return ms[n-1]["msg"].(map[string]any)
	}
	for i, ro := range []any{true, "yes"} {
		m := rtc(i+1, ro)
		ice, _ := m["iceServers"].([]any)
		lines = append(lines, fmt.Sprintf("rtc_start %d: relayOnly=%v ice=%d first=%v", i+1, m["relayOnly"], len(ice), func() any {
			if len(ice) == 0 {
				return nil
			}
			return dig(ice[0].(map[string]any), "username")
		}()))
	}
	mu.Lock()
	lines = append(lines, "turn calls: "+strings.Join(turnCalls, ", "))
	mu.Unlock()
	goldenCompare(t, "iab_b66.golden", lines)
}
