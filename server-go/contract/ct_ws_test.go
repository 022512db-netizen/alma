//go:build contract

// WebSocket endpoints other than /ws/threads' chat flows: connect
// contracts (initial frames, close codes for bad tokens / unknown ids),
// client→server message types and the server→client events they emit.
package contract

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// wsaClosed waits until the server closes w and returns the close code and
// reason (code -1 when the connection ended without a close frame).
func wsaClosed(t *testing.T, w *ctWS, timeout time.Duration) (websocket.StatusCode, string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		w.mu.Lock()
		err := w.err
		w.mu.Unlock()
		if err != nil {
			var ce websocket.CloseError
			if errors.As(err, &ce) {
				return ce.Code, ce.Reason
			}
			return -1, err.Error()
		}
		if time.Now().After(deadline) {
			t.Fatalf("ws: server did not close within %s", timeout)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// wsaOpen asserts that w is still open after d and returns what it got.
func wsaOpen(t *testing.T, w *ctWS, d time.Duration) []map[string]any {
	t.Helper()
	time.Sleep(d)
	w.mu.Lock()
	err := w.err
	w.mu.Unlock()
	if err != nil {
		t.Fatalf("ws: closed unexpectedly: %v", err)
	}
	return w.since(0)
}

// wsaExpectClose dials path and expects the server to close it with code
// (and reason, when non-empty), having sent the given frame types first.
func wsaExpectClose(t *testing.T, path string, code websocket.StatusCode, reason string, frames ...string) []map[string]any {
	t.Helper()
	w := wsDial(t, path)
	got, why := wsaClosed(t, w, 5*time.Second)
	if got != code || (reason != "" && why != reason) {
		t.Fatalf("%s: closed with %d %q, want %d %q", path, got, why, code, reason)
	}
	msgs := w.since(0)
	if len(msgs) != len(frames) {
		t.Fatalf("%s: got frames %v, want types %v", path, msgs, frames)
	}
	for i, f := range frames {
		if msgs[i]["type"] != f {
			t.Fatalf("%s: frame %d is %v, want type %q", path, i, msgs[i], f)
		}
	}
	return msgs
}

func TestWsUnknownPathStaysSilent(t *testing.T) {
	// An unrouted /ws path is accepted and never written to.
	w := wsDial(t, "/ws/ct-no-such-socket")
	if msgs := wsaOpen(t, w, 500*time.Millisecond); len(msgs) != 0 {
		t.Fatalf("unknown socket sent %v", msgs)
	}
}

func TestWsSilentBroadcastChannels(t *testing.T) {
	// These channels send nothing on connect; they only carry broadcasts.
	// route: WS /ws/mcp-resources
	// route: WS /ws/memory
	// route: WS /ws/skills
	// route: WS /ws/providers
	// route: WS /ws/debug-sse
	for _, p := range []string{"/ws/mcp-resources", "/ws/memory", "/ws/skills", "/ws/providers", "/ws/debug-sse"} {
		w := wsDial(t, p)
		if msgs := wsaOpen(t, w, 300*time.Millisecond); len(msgs) != 0 {
			t.Fatalf("%s sent %v on connect", p, msgs)
		}
		// Client frames (even malformed ones) are ignored, the socket stays up.
		w.send(map[string]any{"type": "ct_ping"})
		if err := w.conn.Write(t.Context(), websocket.MessageText, []byte("not json")); err != nil {
			t.Fatalf("%s: write: %v", p, err)
		}
		if msgs := wsaOpen(t, w, 200*time.Millisecond); len(msgs) != 0 {
			t.Fatalf("%s answered a client frame: %v", p, msgs)
		}
	}
}

func TestWsSkillsRefreshBroadcast(t *testing.T) {
	c := newClient(t)
	// route: WS /ws/skills
	a := wsDial(t, "/ws/skills")
	b := wsDial(t, "/ws/skills")
	ma, mb := a.mark(), b.mark()
	resp := c.post("/api/skills/refresh", map[string]any{}).Want(200).Obj()
	assertShape(t, "refresh", resp, obj{"skills": "array"})
	for _, w := range []*ctWS{a, b} {
		mk := ma
		if w == b {
			mk = mb
		}
		m := w.waitFor(mk, 10*time.Second, "skills_refreshed", isType("skills_refreshed"))
		assertShape(t, "skills_refreshed", m, obj{"type": "string", "timestamp": "string", "data": arr{obj{"id": "string", "name": "string"}}})
		if n := len(m["data"].([]any)); n != len(resp["skills"].([]any)) {
			t.Fatalf("skills_refreshed carries %d skills, refresh returned %d", n, len(resp["skills"].([]any)))
		}
		for _, s := range m["data"].([]any) {
			if _, has := s.(map[string]any)["content"]; has {
				t.Fatalf("skills_refreshed carries skill content: %v", s)
			}
		}
	}
}

func TestWsProvidersFanOut(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	// route: WS /ws/providers
	a := wsDial(t, "/ws/providers")
	b := wsDial(t, "/ws/providers")
	ma, mb := a.mark(), b.mark()
	p, _ := ctProvider(t, c, llm, "custom")
	id := str(p["id"])
	for _, x := range []struct {
		w *ctWS
		m int
	}{{a, ma}, {b, mb}} {
		x.w.waitFor(x.m, 5*time.Second, "provider_created", func(m map[string]any) bool {
			return m["type"] == "provider_created" && dig(m, "data", "id") == id
		})
	}
	ma = a.mark()
	c.put("/api/providers/"+esc(id), map[string]any{"enabled": false}).Want(200)
	m := a.waitFor(ma, 5*time.Second, "provider_updated", func(m map[string]any) bool {
		return m["type"] == "provider_updated" && dig(m, "data", "id") == id
	})
	assertShape(t, "provider_updated", m, obj{"type": "string", "timestamp": "string", "data": obj{"id": id, "enabled": false}})
	if _, has := m["data"].(map[string]any)["availableModels"]; has {
		t.Fatalf("provider_updated carries availableModels")
	}
}

func TestWsDebugSSEStreamsTurnDiagnostics(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	th := ctThread(t, c, map[string]any{"model": model})
	tid := str(th["id"])
	llm.On(mockllm.MatchUserText("ct-debug-sse"), mockllm.Reply{Text: "dbg reply", ChunkSize: 3})
	// While a debug client is attached, a chat turn streams its delta /
	// loop diagnostics as {line, source} frames.
	// route: WS /ws/debug-sse
	w := wsDial(t, "/ws/debug-sse")
	mark := w.mark()
	tws := wsDial(t, "/ws/threads")
	evs := turnEvents(t, tws, generate(t, tws, tid, model, "ct-debug-sse"), tid)
	if indexOf(evs, 0, isType("generation_completed")) < 0 {
		t.Fatalf("turn did not complete; types %v", evTypes(evs))
	}
	m := w.waitFor(mark, 10*time.Second, "debug line", func(m map[string]any) bool { return m["line"] != nil })
	assertShape(t, "debug-sse event", m, obj{"line": "string", "source": "string"})
	sawDelta := false
	for _, x := range w.since(mark) {
		assertShape(t, "debug-sse event", x, obj{"line": "string", "source": "string"})
		if x["source"] == "delta" {
			sawDelta = true
		}
	}
	if !sawDelta {
		t.Fatalf("no source=delta line during a turn: %v", w.since(mark))
	}
}

func TestWsMemoryInjectedMessage(t *testing.T) {
	c := newClient(t)
	th := ctThread(t, c, nil)
	tid := str(th["id"])
	// route: WS /ws/memory
	w := wsDial(t, "/ws/memory")
	tws := wsDial(t, "/ws/threads")
	mark, tmark := w.mark(), tws.mark()
	// route: POST /api/threads/:threadId/inject-test-message
	r := c.post("/api/threads/"+esc(tid)+"/inject-test-message", map[string]any{
		"role": "assistant", "parts": []any{map[string]any{"type": "text", "text": "ct-injected"}},
	}).Want(200).Obj()
	assertShape(t, "inject", r, obj{"success": true, "messageId": "string"})
	// NODE-BUG: inject-test-message broadcasts message_added on the memory
	// channel (broadcastToClients → /ws/memory), not on /ws/threads, so an
	// open thread does not see the injected message until it refetches.
	m := w.waitFor(mark, 5*time.Second, "message_added", isType("message_added"))
	assertShape(t, "message_added", m, obj{"type": "message_added", "timestamp": "string", "data": obj{"threadId": tid, "message": obj{"role": "assistant", "parts": "array"}}})
	if _, ok := tws.tryWaitFor(tmark, 300*time.Millisecond, func(m map[string]any) bool {
		return m["type"] == "message_added" && dig(m, "data", "threadId") == tid
	}); ok {
		t.Fatalf("injected message reached /ws/threads (the NODE-BUG above is fixed: update this test)")
	}
	msgs := c.get("/api/threads/" + esc(tid) + "/messages").Want(200).Arr()
	if len(msgs) != 1 || dig(msgs[0], "message", "parts", 0, "text") != "ct-injected" {
		t.Fatalf("persisted: %v", msgs)
	}
}

func TestWsTeamStatusOnConnect(t *testing.T) {
	// route: WS /ws/team
	w := wsDial(t, "/ws/team")
	m := w.waitFor(0, 5*time.Second, "team_status", isType("team_status"))
	assertShape(t, "team_status", m, obj{"type": "string", "timestamp": "string", "team": true, "data": obj{
		"state": "string", "joined": "bool", "teamName": "string|null", "hostUrl": "string|null",
		"memberId": "string|null", "name": "string|null", "email": "string|null", "avatar": "string|null", "lastError": "string|null",
	}})
	// Not joined in a fresh sandbox.
	if dig(m, "data", "joined") != false || dig(m, "data", "state") != "idle" {
		t.Fatalf("team_status in a fresh sandbox: %v", m)
	}
	if msgs := wsaOpen(t, w, 300*time.Millisecond); len(msgs) != 1 {
		t.Fatalf("/ws/team sent more than team_status: %v", msgs)
	}
}

func TestWsSettingsThemePreviewFanOut(t *testing.T) {
	// route: WS /ws/settings
	a := wsDial(t, "/ws/settings")
	b := wsDial(t, "/ws/settings")
	cc := wsDial(t, "/ws/settings")
	key := uniq("ct-theme")
	mb, mc := b.mark(), cc.mark()
	a.send(map[string]any{"type": "theme_preview", "data": map[string]any{"themeId": key}, "extra": "kept"})
	for _, x := range []struct {
		w *ctWS
		m int
	}{{b, mb}, {cc, mc}} {
		got := x.w.waitFor(x.m, 5*time.Second, "theme_preview", func(m map[string]any) bool {
			return m["type"] == "theme_preview" && dig(m, "data", "themeId") == key
		})
		// The frame is relayed as sent, plus a timestamp.
		assertShape(t, "theme_preview", got, obj{"type": "theme_preview", "timestamp": "string", "extra": "kept", "data": obj{"themeId": key}})
	}
	// Other client types are not relayed.
	mb = b.mark()
	a.send(map[string]any{"type": "settings_updated", "data": map[string]any{"ct": key}})
	if m, ok := b.tryWaitFor(mb, 400*time.Millisecond, func(m map[string]any) bool { return dig(m, "data", "ct") == key }); ok {
		t.Fatalf("a client settings_updated frame was relayed: %v", m)
	}
}

func TestWsBrowserRelayToken(t *testing.T) {
	c := newClient(t)
	// route: WS /ws/browser-relay
	wsaExpectClose(t, "/ws/browser-relay", 4001, "Invalid token")
	wsaExpectClose(t, "/ws/browser-relay?token=ct-bad", 4001, "Invalid token")

	tok := str(c.get("/api/chrome-relay/token").Want(200).Obj()["token"])
	if tok == "" {
		t.Fatalf("no relay token")
	}
	a := wsDial(t, "/ws/browser-relay?token="+esc(tok))
	if msgs := wsaOpen(t, a, 300*time.Millisecond); len(msgs) != 0 {
		t.Fatalf("relay sent %v on connect", msgs)
	}
	eventually(t, 5*time.Second, "chrome-relay connected", func() bool {
		return c.get("/api/chrome-relay/status").Want(200).Obj()["connected"] == true
	})
	// A second extension connection replaces the first.
	b := wsDial(t, "/ws/browser-relay?token="+esc(tok))
	wsaClosed(t, a, 5*time.Second)
	wsaOpen(t, b, 200*time.Millisecond)
	b.conn.Close(websocket.StatusNormalClosure, "")
	eventually(t, 5*time.Second, "chrome-relay disconnected", func() bool {
		return c.get("/api/chrome-relay/status").Want(200).Obj()["connected"] == false
	})
}

func TestWsIabRtcBridgeBadToken(t *testing.T) {
	// route: WS /ws/iab-rtc-bridge
	wsaExpectClose(t, "/ws/iab-rtc-bridge", 4403, "bad bridge token")
	wsaExpectClose(t, "/ws/iab-rtc-bridge?token=ct-bad", 4403, "bad bridge token")
}

func TestWsSimulatorOffline(t *testing.T) {
	// route: WS /ws/simulator/:rest
	wsaExpectClose(t, "/ws/simulator/ct-bad", 4400, "bad simulator udid")
	wsaExpectClose(t, "/ws/simulator/"+esc("android:bad id!"), 4400, "bad simulator udid")
	// A well-formed id with no such device: a status frame with state "error".
	for _, id := range []string{"00000000-0000-0000-0000-000000000000", "android:ct-emulator-0"} {
		w := wsDial(t, "/ws/simulator/"+esc(id))
		m := w.waitFor(0, 10*time.Second, "status", isType("status"))
		assertShape(t, "simulator status", m, obj{"type": "status", "udid": id, "state": "error", "error": "string", "mode": "string", "name": "string"})
	}
}

func TestWsScreenOffline(t *testing.T) {
	// No real capture: the sandboxed server has no Computer Use helper, so
	// the first frame is a status that says so.
	// route: WS /ws/screen
	w := wsDial(t, "/ws/screen")
	m := w.waitFor(0, 10*time.Second, "status", isType("status"))
	assertShape(t, "screen status", m, obj{"type": "status", "bound": false, "error": "string", "mode": "string",
		"width": "number", "height": "number", "scale": "number", "locked": "bool"})
}

func TestWsHerdrOffline(t *testing.T) {
	// The sandbox has no herdr socket.
	// route: WS /ws/herdr
	for _, p := range []string{"/ws/herdr", "/ws/herdr?client=desktop"} {
		w := wsDial(t, p)
		m := w.waitFor(0, 5*time.Second, "herdr status", isType("herdr"))
		assertShape(t, "herdr status", m, obj{"type": "herdr", "online": false, "reason": "string"})
	}
	// route: WS /ws/herdr/chat
	wsaExpectClose(t, "/ws/herdr/chat", 4404, "pane_not_found")
	wsaExpectClose(t, "/ws/herdr/chat?pane=ct-none", 4404, "pane_not_found")
	// route: WS /ws/herdr/screen
	wsaExpectClose(t, "/ws/herdr/screen", 4400, "pane required")
	// An unknown pane while herdr is offline: held open, nothing sent.
	w := wsDial(t, "/ws/herdr/screen?pane=ct-none")
	if msgs := wsaOpen(t, w, 500*time.Millisecond); len(msgs) != 0 {
		t.Fatalf("herdr screen for an unknown pane sent %v", msgs)
	}
}

func TestWsPluginsHello(t *testing.T) {
	// route: WS /ws/plugins
	w := wsDial(t, "/ws/plugins")
	h := w.waitFor(0, 5*time.Second, "plugin_ui_hello", isType("plugin_ui_hello"))
	assertShape(t, "hello", h, obj{"type": "plugin_ui_hello", "data": obj{"version": 2.0}})
	sb := w.waitFor(0, 5*time.Second, "plugin_statusbar_update", isType("plugin_statusbar_update"))
	assertShape(t, "statusbar", sb, obj{"type": "plugin_statusbar_update", "data": obj{"items": "array"}})
	pn := w.waitFor(0, 5*time.Second, "plugin_panels_update", isType("plugin_panels_update"))
	assertShape(t, "panels", pn, obj{"type": "plugin_panels_update", "data": obj{"panels": "array"}})
	if msgs := w.since(0); msgs[0]["type"] != "plugin_ui_hello" {
		t.Fatalf("first frame is not the hello: %v", msgs)
	}
	// Responses to unknown requests / cancels and malformed frames are ignored.
	mark := w.mark()
	w.send(map[string]any{"type": "plugin_ui_respond", "data": map[string]any{"requestId": "ct-none", "value": "x"}})
	w.send(map[string]any{"type": "plugin_progress_cancel", "data": map[string]any{"progressId": "ct-none"}})
	w.conn.Write(t.Context(), websocket.MessageText, []byte("{"))
	wsaOpen(t, w, 300*time.Millisecond)
	if msgs := w.since(mark); len(msgs) != 0 {
		t.Fatalf("plugins answered client frames: %v", msgs)
	}
}

func TestWsIabHostRelay(t *testing.T) {
	c := newClient(t)
	th := ctThread(t, c, nil)
	tid := str(th["id"])

	// route: WS /ws/iab-host
	host := wsDial(t, "/ws/iab-host")
	wel := host.waitFor(0, 5*time.Second, "welcome", isType("welcome"))
	assertShape(t, "welcome", wel, obj{"type": "welcome", "version": 1.0, "engine": "string"})
	host.send(map[string]any{"type": "hello", "targets": []any{}})

	// With a host connected, a phone's /ws/iab/<thread> is relayed to it.
	// route: WS /ws/iab/:rest
	mark := host.mark()
	phone := wsDial(t, "/ws/iab/"+esc(tid))
	open := host.waitFor(mark, 5*time.Second, "live_open", func(m map[string]any) bool {
		return m["type"] == "live_open" && m["threadId"] == tid
	})
	assertShape(t, "live_open", open, obj{"type": "live_open", "sid": "string", "threadId": tid, "workspaceId": "string"})
	sid := str(open["sid"])

	// phone → host
	mark = host.mark()
	phone.send(map[string]any{"type": "tap", "x": 1, "y": 2})
	fwd := host.waitFor(mark, 5*time.Second, "live", func(m map[string]any) bool { return m["type"] == "live" && m["sid"] == sid })
	assertShape(t, "live (to host)", fwd, obj{"type": "live", "sid": sid, "msg": obj{"type": "tap", "x": 1.0, "y": 2.0}})

	// host → phone: msg is delivered as-is; unknown sids and bad frames are dropped.
	host.send(map[string]any{"type": "live", "sid": "ct-none", "msg": map[string]any{"type": "status", "ct": "wrong"}})
	host.send(map[string]any{"type": "live", "sid": sid, "msg": map[string]any{"type": "tabs", "tabs": []any{}, "activeId": "ct-tab"}})
	got := phone.waitFor(0, 5*time.Second, "tabs", isType("tabs"))
	assertShape(t, "tabs (to phone)", got, obj{"type": "tabs", "tabs": "array", "activeId": "ct-tab"})
	for _, m := range phone.since(0) {
		if m["ct"] == "wrong" {
			t.Fatalf("a frame for another sid reached the phone: %v", m)
		}
	}

	// A newer host replaces this one (close 4000) and is sent live_open for
	// every phone still watching.
	host2 := wsDial(t, "/ws/iab-host")
	code, why := wsaClosed(t, host, 5*time.Second)
	if code != 4000 || why != "replaced by a newer host" {
		t.Fatalf("replaced host closed with %d %q", code, why)
	}
	host2.waitFor(0, 5*time.Second, "welcome", isType("welcome"))
	host2.waitFor(0, 5*time.Second, "live_open again", func(m map[string]any) bool { return m["type"] == "live_open" && m["sid"] == sid })

	// Phone leaves → live_close.
	mark = host2.mark()
	phone.conn.Close(websocket.StatusNormalClosure, "")
	host2.waitFor(mark, 5*time.Second, "live_close", func(m map[string]any) bool { return m["type"] == "live_close" && m["sid"] == sid })

	// Host leaves → relayed phones get status{bound:false} and an empty strip.
	phone2 := wsDial(t, "/ws/iab/"+esc(tid))
	host2.waitFor(mark, 5*time.Second, "live_open phone2", func(m map[string]any) bool { return m["type"] == "live_open" && m["sid"] != sid })
	host2.conn.Close(websocket.StatusNormalClosure, "")
	st := phone2.waitFor(0, 5*time.Second, "status bound:false", isType("status"))
	assertShape(t, "status", st, obj{"type": "status", "bound": false})
	tb := phone2.waitFor(0, 5*time.Second, "empty tabs", isType("tabs"))
	assertShape(t, "tabs", tb, obj{"type": "tabs", "tabs": arr{}, "activeId": ""})
}

func TestWsIabNoHost(t *testing.T) {
	c := newClient(t)
	th := ctThread(t, c, nil)
	// Without a native host (and no Electron webview in the headless server)
	// the phone socket is held open and stays quiet.
	// route: WS /ws/iab/:rest
	w := wsDial(t, "/ws/iab/"+esc(str(th["id"])))
	for _, m := range wsaOpen(t, w, 500*time.Millisecond) {
		if m["type"] == "frame" {
			t.Fatalf("frame without a browser: %v", m)
		}
	}
}

func TestWsPreviewUnknownWorkspace(t *testing.T) {
	// No preview server running: no preview_status on connect.
	// route: WS /ws/preview/:rest
	w := wsDial(t, "/ws/preview/ct-none")
	if msgs := wsaOpen(t, w, 400*time.Millisecond); len(msgs) != 0 {
		t.Fatalf("preview sent %v", msgs)
	}
}

func TestWsBunUnknownExecution(t *testing.T) {
	// route: WS /ws/bun/:rest
	w := wsDial(t, "/ws/bun/ct-none")
	if msgs := wsaOpen(t, w, 400*time.Millisecond); len(msgs) != 0 {
		t.Fatalf("bun sent %v for an unknown execution", msgs)
	}
}

// wsaWorkspace creates a workspace on a fresh temp dir and removes it when
// the test ends.
func wsaWorkspace(t *testing.T, c *ctClient) (map[string]any, string) {
	t.Helper()
	dir := t.TempDir()
	if p, err := filepath.EvalSymlinks(dir); err == nil {
		dir = p
	}
	ws := c.post("/api/workspaces", map[string]any{"path": dir, "name": uniq("ct-ws")}).Want(201).Obj()
	id := str(ws["id"])
	t.Cleanup(func() { c.del("/api/workspaces/" + esc(id)) })
	return ws, dir
}

func wsaTreeHas(nodes any, name string) bool {
	list, _ := nodes.([]any)
	for _, n := range list {
		if dig(n, "name") == name || wsaTreeHas(dig(n, "children"), name) {
			return true
		}
	}
	return false
}

func TestWsWorkspaceFileWatch(t *testing.T) {
	c := newClient(t)
	// route: WS /ws/workspace/:rest
	msgs := wsaExpectClose(t, "/ws/workspace/ct-none", 1005, "", "error")
	assertShape(t, "error", msgs[0], obj{"type": "error", "error": "Workspace not found"})

	ws, dir := wsaWorkspace(t, c)
	if err := os.WriteFile(filepath.Join(dir, "seen.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".hidden-ct"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	w := wsDial(t, "/ws/workspace/"+esc(str(ws["id"])))
	tree := w.waitFor(0, 10*time.Second, "file_tree_sync", isType("file_tree_sync"))
	assertShape(t, "file_tree_sync", tree, obj{"type": "file_tree_sync", "files": arr{obj{"name": "string", "path": "string", "type": "string", "children?": "array"}}})
	if !wsaTreeHas(tree["files"], "seen.txt") || wsaTreeHas(tree["files"], ".hidden-ct") {
		t.Fatalf("initial tree: %v", tree["files"])
	}

	// set_show_hidden_files rebuilds the tree at once.
	mark := w.mark()
	w.send(map[string]any{"type": "set_show_hidden_files", "showHiddenFiles": true})
	w.waitFor(mark, 10*time.Second, "tree with hidden files", func(m map[string]any) bool {
		return m["type"] == "file_tree_sync" && wsaTreeHas(m["files"], ".hidden-ct")
	})

	// A new file: file_change, then (debounced) a fresh tree.
	mark = w.mark()
	if err := os.WriteFile(filepath.Join(dir, "added-ct.txt"), []byte("y"), 0o644); err != nil {
		t.Fatal(err)
	}
	ch := w.waitFor(mark, 15*time.Second, "file_change add", func(m map[string]any) bool {
		return m["type"] == "file_change" && strings.HasSuffix(str(m["path"]), "added-ct.txt")
	})
	assertShape(t, "file_change", ch, obj{"type": "file_change", "eventType": "string", "path": "added-ct.txt", "timestamp": "string"})
	if et := ch["eventType"]; et != "add" && et != "change" {
		t.Fatalf("file_change eventType %v", et)
	}
	w.waitFor(mark, 15*time.Second, "tree after add", func(m map[string]any) bool {
		return m["type"] == "file_tree_sync" && wsaTreeHas(m["files"], "added-ct.txt")
	})
}

func TestWsTerminalSession(t *testing.T) {
	c := newClient(t)
	// route: WS /ws/terminal/:rest
	msgs := wsaExpectClose(t, "/ws/terminal/ct-none", 1005, "", "error")
	assertShape(t, "error", msgs[0], obj{"type": "error", "error": "Terminal session not found"})

	ws, _ := wsaWorkspace(t, c)
	sess := c.post("/api/terminal/create", map[string]any{"workspaceId": ws["id"]}).Want(200).Obj()
	sid := str(sess["sessionId"])
	killed := false
	t.Cleanup(func() {
		if !killed {
			c.del("/api/terminal/" + esc(sid))
		}
	})

	a := wsDial(t, "/ws/terminal/"+esc(sid))
	first := a.waitFor(0, 5*time.Second, "terminal_resize", isType("terminal_resize"))
	assertShape(t, "grid", first, obj{"type": "terminal_resize", "cols": 80.0, "rows": 24.0})
	if a.since(0)[0]["type"] != "terminal_resize" {
		t.Fatalf("first frame is not the grid: %v", a.since(0))
	}

	// input → output.
	mark := a.mark()
	a.send(map[string]any{"type": "input", "data": "echo ct-term-$((40+2))\r"})
	a.waitFor(mark, 15*time.Second, "terminal_output", func(m map[string]any) bool {
		return m["type"] == "terminal_output" && strings.Contains(str(m["data"]), "ct-term-42")
	})

	// A late joiner gets the grid and the scrollback.
	b := wsDial(t, "/ws/terminal/"+esc(sid))
	b.waitFor(0, 5*time.Second, "grid", isType("terminal_resize"))
	b.waitFor(0, 5*time.Second, "scrollback", func(m map[string]any) bool {
		return m["type"] == "terminal_output" && strings.Contains(str(m["data"]), "ct-term-42")
	})

	// The PTY runs at the smallest grid any client reported; every client hears it.
	ma, mb := a.mark(), b.mark()
	a.send(map[string]any{"type": "resize", "cols": 100, "rows": 30})
	isGrid := func(c, r float64) func(map[string]any) bool {
		return func(m map[string]any) bool { return m["type"] == "terminal_resize" && m["cols"] == c && m["rows"] == r }
	}
	a.waitFor(ma, 5*time.Second, "100x30 (a)", isGrid(100, 30))
	b.waitFor(mb, 5*time.Second, "100x30 (b)", isGrid(100, 30))
	ma, mb = a.mark(), b.mark()
	b.send(map[string]any{"type": "resize", "cols": 90, "rows": 40})
	a.waitFor(ma, 5*time.Second, "90x30 (a)", isGrid(90, 30))
	b.waitFor(mb, 5*time.Second, "90x30 (b)", isGrid(90, 30))
	// A larger request than the effective grid is answered with the grid.
	ma = a.mark()
	a.send(map[string]any{"type": "resize", "cols": 120, "rows": 50})
	a.waitFor(ma, 5*time.Second, "grid answer", isGrid(90, 40))
	// The smaller client leaves → the others get their size back.
	ma = a.mark()
	b.conn.Close(websocket.StatusNormalClosure, "")
	a.waitFor(ma, 5*time.Second, "grid after leave", isGrid(120, 50))

	// Killing the session tells the clients.
	ma = a.mark()
	c.del("/api/terminal/" + esc(sid)).Want(200, 204)
	killed = true
	a.waitFor(ma, 5*time.Second, "terminal_killed or exit", isType("terminal_killed", "terminal_exit"))
}

func TestWsHandoffUserQuestions(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	th := ctThread(t, c, map[string]any{"model": model})
	tid := str(th["id"])

	// route: WS /ws/handoff/user-questions
	q := wsDial(t, "/ws/handoff/user-questions")
	// route: WS /ws/handoff/tool-approvals
	ap := wsDial(t, "/ws/handoff/tool-approvals")
	if msgs := wsaOpen(t, q, 200*time.Millisecond); len(msgs) != 0 {
		t.Fatalf("user-questions sent %v on connect", msgs)
	}

	const callID = "call_ct_ask_1"
	llm.On(func(r *mockllm.Request) bool { return r.Stream && r.HasToolResult(callID) }, mockllm.Reply{Text: "ct-ask-done"})
	llm.Once(func(r *mockllm.Request) bool { return r.Stream && strings.Contains(r.LastUserText(), "ct-ask-turn") }, mockllm.Reply{
		ToolCalls: []mockllm.ToolCall{{ID: callID, Name: "AskUserQuestion",
			Args: `{"questions":[{"question":"Which ct option?","header":"ct","options":[{"label":"Alpha"},{"label":"Beta"}]}]}`}},
	})
	tws := wsDial(t, "/ws/threads")
	mark := generate(t, tws, tid, model, "ct-ask-turn")

	show := q.waitFor(0, 30*time.Second, "show", isType("show"))
	assertShape(t, "show", show, obj{"type": "show", "request": obj{
		"requestId": "string", "source": "claude", "threadId": tid, "metadata": "object",
		"questions": arr{obj{"question": "string", "header": "string", "multiSelect": "bool", "options": arr{obj{"label": "string"}}}},
	}})
	if dig(show, "request", "questions", 0, "question") != "Which ct option?" || dig(show, "request", "metadata", "toolCallId") != callID {
		t.Fatalf("show request: %v", show)
	}
	reqID := str(dig(show, "request", "requestId"))

	r := c.post("/api/handoff/user-questions", map[string]any{"requestId": reqID, "response": map[string]any{
		"action": "accept", "answers": []any{map[string]any{"selected": []string{"Beta"}}},
	}}).Want(200).Obj()
	if r["ok"] != true {
		t.Fatalf("answer: %v", r)
	}
	res := q.waitFor(0, 10*time.Second, "resolved", isType("resolved"))
	assertShape(t, "resolved", res, obj{"type": "resolved", "decision": obj{"requestId": reqID, "action": "accept"}})

	evs := turnEvents(t, tws, mark, tid)
	if indexOf(evs, 0, isType("generation_completed")) < 0 {
		t.Fatalf("turn did not complete; types %v", evTypes(evs))
	}
	var follow *mockllm.Request
	for _, x := range llm.RequestsOf(mockllm.KindChat) {
		if x.HasToolResult(callID) {
			x := x
			follow = &x
		}
	}
	if follow == nil || !strings.Contains(string(follow.Body), "Beta") {
		t.Fatalf("tool result does not carry the answer")
	}
	// ALMA_TOOL_APPROVAL=auto: no approval card was raised.
	if msgs := ap.since(0); len(msgs) != 0 {
		t.Fatalf("tool-approvals sent %v", msgs)
	}
}
