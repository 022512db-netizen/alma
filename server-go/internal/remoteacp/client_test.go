package remoteacp

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestClientOpenSendCloseAndGzipRetry(t *testing.T) {
	var (
		openCount    atomic.Int32
		sendCount    atomic.Int32
		deleteCount  atomic.Int32
		sawGzip      atomic.Bool
		sawLargeText atomic.Bool
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/acp/sessions":
			n := openCount.Add(1)
			if n == 1 {
				http.Error(w, "bad gateway", http.StatusBadGateway)
				return
			}
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["auto_approve"] != true || body["native_activity"] != true {
				http.Error(w, "bad options", http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"acp_id":"acp-123"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/acp/sessions/acp-123/send":
			n := sendCount.Add(1)
			var raw []byte
			if r.Header.Get("Content-Encoding") == "gzip" {
				sawGzip.Store(true)
				gr, err := gzip.NewReader(r.Body)
				if err != nil {
					http.Error(w, err.Error(), http.StatusBadRequest)
					return
				}
				raw, _ = io.ReadAll(gr)
				gr.Close()
			} else {
				raw, _ = io.ReadAll(r.Body)
			}
			if n == 2 {
				http.Error(w, "unavailable", http.StatusServiceUnavailable)
				return
			}
			if len(raw) >= 70*1024 && strings.Contains(string(raw), "payload-big") {
				sawLargeText.Store(true)
			}
			w.WriteHeader(http.StatusAccepted)
		case r.Method == http.MethodDelete && r.URL.Path == "/api/acp/sessions/acp-123":
			deleteCount.Add(1)
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "test-token", true)
	acpID, err := c.Open(context.Background(), true)
	if err != nil {
		t.Fatalf("Open error: %v", err)
	}
	if acpID != "acp-123" || openCount.Load() != 2 {
		t.Fatalf("unexpected open state: acpID=%q count=%d", acpID, openCount.Load())
	}

	// 小包不压缩
	if err := c.Send(context.Background(), map[string]any{"jsonrpc": "2.0", "id": 1, "method": "ping"}); err != nil {
		t.Fatalf("small Send error: %v", err)
	}
	if sawGzip.Load() {
		t.Fatal("small payload should not be gzipped")
	}

	// >=64KB 大包自动 gzip + 503 重试
	bigStr := strings.Repeat("payload-big-", 7000)
	if err := c.Send(context.Background(), map[string]any{"jsonrpc": "2.0", "id": 2, "params": bigStr}); err != nil {
		t.Fatalf("large Send error: %v", err)
	}
	if !sawGzip.Load() || !sawLargeText.Load() || sendCount.Load() != 3 {
		t.Fatalf("unexpected gzip/retry state: gzip=%v big=%v sendCount=%d", sawGzip.Load(), sawLargeText.Load(), sendCount.Load())
	}

	// Close 必须幂等只发一次 DELETE
	_ = c.Close()
	_ = c.Close()
	if deleteCount.Load() != 1 {
		t.Fatalf("deleteCount = %d, want 1", deleteCount.Load())
	}
}

func TestClientStreamEventsReconnectAndFatal(t *testing.T) {
	var connAttempt atomic.Int32
	var afterQueries []string
	var qMu sync.Mutex

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/acp/sessions":
			_, _ = w.Write([]byte(`{"acp_id":"acp-sse"}`))
		case "/api/acp/sessions/acp-sse/events":
			n := connAttempt.Add(1)
			qMu.Lock()
			afterQueries = append(afterQueries, r.URL.Query().Get("after"))
			qMu.Unlock()
			w.Header().Set("Content-Type", "text/event-stream")
			fl, _ := w.(http.Flusher)
			if n == 1 {
				_, _ = fmt.Fprint(w, ": heartbeat\n\n")
				_, _ = fmt.Fprint(w, "event: rpc\nid: 1\ndata: {\"id\":1}\n\n")
				_, _ = fmt.Fprint(w, "event: rpc\nid: 2\ndata: {\"part1\":\n")
				_, _ = fmt.Fprint(w, "data: 123}\n\n")
				if fl != nil {
					fl.Flush()
				}
				return // 模拟断线
			}
			_, _ = fmt.Fprint(w, "event: rpc\nid: 3\ndata: {\"id\":3}\n\n")
			_, _ = fmt.Fprint(w, "event: closed\nid: 4\ndata: {}\n\n")
			if fl != nil {
				fl.Flush()
			}
		case "/api/acp/sessions/acp-sse":
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "test-token", true)
	if _, err := c.Open(context.Background(), false); err != nil {
		t.Fatalf("Open error: %v", err)
	}
	defer c.Close()

	var events []string
	if err := c.StreamEvents(context.Background(), io.Discard, func(raw string) {
		events = append(events, raw)
	}); err != nil {
		t.Fatalf("StreamEvents error: %v", err)
	}
	if len(events) != 3 {
		t.Fatalf("expected 3 rpc events, got %d: %v", len(events), events)
	}
	if events[1] != "{\"part1\":\n123}" {
		t.Fatalf("unexpected multiline data event: %q", events[1])
	}
	qMu.Lock()
	defer qMu.Unlock()
	if len(afterQueries) != 2 || afterQueries[0] != "0" || afterQueries[1] != "2" {
		t.Fatalf("unexpected reconnect after queries: %v", afterQueries)
	}
	if c.LastSeq() != 4 {
		t.Fatalf("LastSeq = %d, want 4", c.LastSeq())
	}

	// 验证 404 致命状态停止
	srv404 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/acp/sessions" {
			_, _ = w.Write([]byte(`{"acp_id":"acp-404"}`))
			return
		}
		http.Error(w, "gone", http.StatusNotFound)
	}))
	defer srv404.Close()
	c404 := NewClient(srv404.URL, "test-token", true)
	_, _ = c404.Open(context.Background(), false)
	defer c404.Close()
	var errBuf bytes.Buffer
	err := c404.StreamEvents(context.Background(), &errBuf, nil)
	if err == nil || !strings.Contains(errBuf.String(), "404") {
		t.Fatalf("expected 404 fatal stop, err=%v stderr=%q", err, errBuf.String())
	}
}

func TestStreamChunkCoalescer(t *testing.T) {
	var (
		mu   sync.Mutex
		outs []string
	)
	c := newStreamChunkCoalescer(40*time.Millisecond, 256, func(s string) {
		mu.Lock()
		outs = append(outs, s)
		mu.Unlock()
	})

	mkChunk := func(sid, utype, txt string) string {
		return fmt.Sprintf(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":%q,"update":{"sessionUpdate":%q,"content":{"type":"text","text":%q}}}}`, sid, utype, txt)
	}

	// 两个同 key chunk 应合并；切换 type 立即 flush 前面
	c.Push(mkChunk("s1", "agent_thought_chunk", "思"))
	c.Push(mkChunk("s1", "agent_thought_chunk", "考"))
	c.Push(mkChunk("s1", "agent_message_chunk", "答"))
	c.Push(mkChunk("s1", "agent_message_chunk", "案"))
	// 非 chunk 应立即 flush 前面再原样输出
	c.Push(`{"jsonrpc":"2.0","id":9,"result":{"ok":true}}`)
	// 超出 maxChars 应立即触发 flush
	c.Push(mkChunk("s1", "agent_message_chunk", strings.Repeat("x", 300)))
	// 定时 flush
	c.Push(mkChunk("s1", "agent_message_chunk", "tail"))
	time.Sleep(80 * time.Millisecond)
	c.Close()

	mu.Lock()
	defer mu.Unlock()
	if len(outs) != 5 {
		t.Fatalf("expected 5 coalesced outputs, got %d: %v", len(outs), outs)
	}
	if !strings.Contains(outs[0], `"text":"思考"`) {
		t.Fatalf("outs[0] = %s", outs[0])
	}
	if !strings.Contains(outs[1], `"text":"答案"`) {
		t.Fatalf("outs[1] = %s", outs[1])
	}
	if outs[2] != `{"jsonrpc":"2.0","id":9,"result":{"ok":true}}` {
		t.Fatalf("outs[2] = %s", outs[2])
	}
	if !strings.Contains(outs[3], strings.Repeat("x", 300)) {
		t.Fatalf("outs[3] missing large text")
	}
	if !strings.Contains(outs[4], `"text":"tail"`) {
		t.Fatalf("outs[4] = %s", outs[4])
	}
}

func TestRunStreamAndSpawnProcessIntegration(t *testing.T) {
	wsDir := t.TempDir()

	var (
		mu             sync.Mutex
		receivedRPCs   []map[string]any
		sseWaitCh      = make(chan string, 16)
		bridgeAttached atomic.Bool
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/acp/sessions":
			_, _ = w.Write([]byte(`{"acp_id":"acp-run"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/bridge/poll":
			bridgeAttached.Store(true)
			if r.URL.Query().Get("wait") == "0" {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			<-r.Context().Done()
		case r.Method == http.MethodPost && r.URL.Path == "/api/bridge/disconnect":
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodGet && r.URL.Path == "/api/acp/sessions/acp-run/events":
			w.Header().Set("Content-Type", "text/event-stream")
			fl, _ := w.(http.Flusher)
			seq := 0
			for {
				select {
				case <-r.Context().Done():
					return
				case frame, ok := <-sseWaitCh:
					if !ok {
						seq++
						_, _ = fmt.Fprintf(w, "event: closed\nid: %d\ndata: {}\n\n", seq)
						if fl != nil {
							fl.Flush()
						}
						return
					}
					seq++
					_, _ = fmt.Fprintf(w, "event: rpc\nid: %d\ndata: %s\n\n", seq, frame)
					if fl != nil {
						fl.Flush()
					}
				}
			}
		case r.Method == http.MethodPost && r.URL.Path == "/api/acp/sessions/acp-run/send":
			var bodyBytes []byte
			if r.Header.Get("Content-Encoding") == "gzip" {
				gr, _ := gzip.NewReader(r.Body)
				bodyBytes, _ = io.ReadAll(gr)
				gr.Close()
			} else {
				bodyBytes, _ = io.ReadAll(r.Body)
			}
			var msg map[string]any
			_ = json.Unmarshal(bodyBytes, &msg)
			mu.Lock()
			receivedRPCs = append(receivedRPCs, msg)
			mu.Unlock()

			method, _ := msg["method"].(string)
			switch method {
			case "session/new":
				reply, _ := json.Marshal(map[string]any{
					"jsonrpc": "2.0",
					"id":      msg["id"],
					"result": map[string]any{
						"sessionId": "sess-1",
						"configOptions": []any{
							map[string]any{
								"id":           "model",
								"currentValue": "base-a",
								"options": []any{
									map[string]any{"value": "base-a"},
									map[string]any{"value": "gemini-4-neon"},
								},
							},
						},
					},
				})
				sseWaitCh <- string(reply)
			case "session/set_config_option":
				params, _ := msg["params"].(map[string]any)
				val, _ := params["value"].(string)
				cid, _ := params["configId"].(string)
				reply, _ := json.Marshal(map[string]any{
					"jsonrpc": "2.0",
					"id":      msg["id"],
					"result": map[string]any{
						"configOptions": []any{
							map[string]any{"id": cid, "currentValue": val},
						},
					},
				})
				sseWaitCh <- string(reply)
			case "session/prompt":
				sseWaitCh <- `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"sess-1","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"你好"}}}}`
				sseWaitCh <- `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"sess-1","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"世界"}}}}`
				reply, _ := json.Marshal(map[string]any{
					"jsonrpc": "2.0",
					"id":      msg["id"],
					"result":  map[string]any{"stopReason": "end_turn"},
				})
				sseWaitCh <- string(reply)
			}
			w.WriteHeader(http.StatusAccepted)
		case r.Method == http.MethodDelete && r.URL.Path == "/api/acp/sessions/acp-run":
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cfg := &Config{
		BaseURL:       srv.URL,
		Token:         "test-token",
		BridgeEnabled: true,
		AllowExec:     true,
		AutoApprove:   true,
		CoalesceMS:    30,
		DefaultModel:  "gemini-4-neon",
		DefaultEffort: "high",
		RequireModel:  true,
	}
	envMap := ConfigToEnv(cfg)
	var envSlice []string
	for k, v := range envMap {
		if v != nil {
			envSlice = append(envSlice, k+"="+*v)
		}
	}

	var stderrBuf bytes.Buffer
	proc, err := SpawnProcess(InternalCommand, nil, wsDir, envSlice, &stderrBuf)
	if err != nil {
		t.Fatalf("SpawnProcess error: %v", err)
	}

	outLines := make(chan string, 16)
	go func() {
		defer close(outLines)
		reader := bufio.NewReaderSize(proc.Stdout, 64*1024)
		for {
			ln, rerr := readFullLine(reader)
			if s := strings.TrimSpace(ln); s != "" {
				outLines <- s
			}
			if rerr != nil {
				return
			}
		}
	}()

	// 1. session/new
	newReq, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "session/new",
		"params":  map[string]any{"cwd": wsDir},
	})
	_, _ = io.WriteString(proc.Stdin, string(newReq)+"\n")

	select {
	case ln := <-outLines:
		if !strings.Contains(ln, `"sessionId":"sess-1"`) {
			t.Fatalf("unexpected session/new reply: %s", ln)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting session/new response")
	}

	// 2. 发送超 100KB 大行 prompt，验证无 64KB bufio.Scanner 截断限制，并触发模型与思考强度同步
	hugePrompt := strings.Repeat("Z", 100*1024)
	promptReq, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "session/prompt",
		"params": map[string]any{
			"sessionId": "sess-1",
			"prompt":    []any{map[string]any{"type": "text", "text": hugePrompt}},
		},
	})
	_, _ = io.WriteString(proc.Stdin, string(promptReq)+"\n")

	var gotMerged, gotPromptReply bool
	deadline := time.After(4 * time.Second)
	for !(gotMerged && gotPromptReply) {
		select {
		case ln, ok := <-outLines:
			if !ok {
				t.Fatalf("stdout closed prematurely, stderr=%s", stderrBuf.String())
			}
			if strings.Contains(ln, `"text":"你好世界"`) {
				gotMerged = true
			}
			if strings.Contains(ln, `"stopReason":"end_turn"`) {
				gotPromptReply = true
			}
		case <-deadline:
			t.Fatalf("timeout waiting prompt outputs: merged=%v reply=%v", gotMerged, gotPromptReply)
		}
	}

	if !bridgeAttached.Load() {
		t.Fatal("expected local bridge to attach")
	}

	// 校验收到 set_config_option(model) -> set_config_option(thought_level) -> prompt
	mu.Lock()
	var methods []string
	var sawHugePrompt bool
	for _, m := range receivedRPCs {
		meth, _ := m["method"].(string)
		methods = append(methods, meth)
		if meth == "session/prompt" {
			b, _ := json.Marshal(m)
			if strings.Contains(string(b), hugePrompt) {
				sawHugePrompt = true
			}
		}
	}
	mu.Unlock()
	if !sawHugePrompt {
		t.Fatal("server did not receive intact >100KB prompt")
	}
	if len(methods) < 4 || methods[0] != "session/new" || methods[1] != "session/set_config_option" || methods[2] != "session/set_config_option" || methods[3] != "session/prompt" {
		t.Fatalf("unexpected RPC call sequence: %v", methods)
	}

	_ = proc.Stdin.Close()
	_ = proc.Kill()
	select {
	case <-proc.Exited:
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting process exit")
	}
	code, _ := proc.ExitStatus()
	if code != 0 {
		t.Fatalf("unexpected exit code %d, stderr=%s", code, stderrBuf.String())
	}
}

func TestRunStreamRequireModelErrorAndSendFailureRPCError(t *testing.T) {
	sseCh := make(chan string, 8)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/acp/sessions":
			_, _ = w.Write([]byte(`{"acp_id":"acp-err"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/acp/sessions/acp-err/events":
			w.Header().Set("Content-Type", "text/event-stream")
			fl, _ := w.(http.Flusher)
			seq := 0
			for {
				select {
				case <-r.Context().Done():
					return
				case frame := <-sseCh:
					seq++
					_, _ = fmt.Fprintf(w, "event: rpc\nid: %d\ndata: %s\n\n", seq, frame)
					if fl != nil {
						fl.Flush()
					}
				}
			}
		case r.Method == http.MethodPost && r.URL.Path == "/api/acp/sessions/acp-err/send":
			var msg map[string]any
			_ = json.NewDecoder(r.Body).Decode(&msg)
			switch msg["method"] {
			case "session/new":
				reply, _ := json.Marshal(map[string]any{
					"jsonrpc": "2.0",
					"id":      msg["id"],
					"result": map[string]any{
						"sessionId": "sess-err",
						"configOptions": []any{
							map[string]any{
								"id":           "model",
								"currentValue": "other-model",
								"options":      []any{map[string]any{"value": "other-model"}},
							},
						},
					},
				})
				sseCh <- string(reply)
				w.WriteHeader(http.StatusAccepted)
			case "session/prompt":
				http.Error(w, "gone", http.StatusGone)
			default:
				w.WriteHeader(http.StatusAccepted)
			}
		case r.Method == http.MethodDelete && r.URL.Path == "/api/acp/sessions/acp-err":
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer srv.Close()

	cfg := &Config{
		BaseURL:       srv.URL,
		Token:         "test-token",
		BridgeEnabled: false,
		CoalesceMS:    10,
		DefaultModel:  "missing-model",
		RequireModel:  true,
	}

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	var stderrBuf bytes.Buffer

	done := make(chan error, 1)
	go func() {
		done <- RunStream(context.Background(), cfg, t.TempDir(), inR, outW, &stderrBuf)
		outW.Close()
	}()

	reader := bufio.NewReader(outR)
	_, _ = io.WriteString(inW, `{"jsonrpc":"2.0","id":10,"method":"session/new","params":{}}`+"\n")
	line1, err := readFullLine(reader)
	if err != nil || !strings.Contains(line1, `"sess-err"`) {
		t.Fatalf("unexpected session/new response: line=%q err=%v", line1, err)
	}

	_, _ = io.WriteString(inW, `{"jsonrpc":"2.0","id":11,"method":"session/prompt","params":{"sessionId":"sess-err"}}`+"\n")
	line2, err := readFullLine(reader)
	if err != nil || !strings.Contains(line2, `"error"`) || !strings.Contains(line2, `"id":11`) {
		t.Fatalf("expected JSON-RPC error on id=11, got line=%q err=%v", line2, err)
	}

	// 验证 RequireModel=false 时 Send 410 返回 JSON-RPC error 并终止
	_ = inW.Close()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting RunStream exit")
	}

	cfg2 := &Config{BaseURL: srv.URL, Token: "test-token", BridgeEnabled: false, CoalesceMS: 0}
	inR2, inW2 := io.Pipe()
	outR2, outW2 := io.Pipe()
	done2 := make(chan error, 1)
	go func() {
		done2 <- RunStream(context.Background(), cfg2, t.TempDir(), inR2, outW2, &stderrBuf)
		outW2.Close()
	}()
	reader2 := bufio.NewReader(outR2)
	_, _ = io.WriteString(inW2, `{"jsonrpc":"2.0","id":20,"method":"session/prompt","params":{"sessionId":"sess-err"}}`+"\n")
	line3, err := readFullLine(reader2)
	if err != nil || !strings.Contains(line3, `"error"`) || !strings.Contains(line3, "410") {
		t.Fatalf("expected 410 JSON-RPC error, got line=%q err=%v", line3, err)
	}
	_ = inW2.Close()
	select {
	case <-done2:
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting RunStream 410 exit")
	}
}
