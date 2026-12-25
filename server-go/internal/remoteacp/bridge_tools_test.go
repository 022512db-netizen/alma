package remoteacp

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/text/encoding/simplifiedchinese"
)

func TestLocalBridgePollBatchSwitchDisconnectAnd401(t *testing.T) {
	ws1 := t.TempDir()
	ws2 := t.TempDir()
	if err := os.WriteFile(filepath.Join(ws1, "hello.txt"), []byte("bridge-ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws1, ".agy-remote-target.json"), []byte(`{"target_machine":"win-worker"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	var (
		mu             sync.Mutex
		pollQueries    []map[string]string
		results        = make(map[string]map[string]any)
		disconnectHit  atomic.Bool
		dispatchedOnce atomic.Bool
		resultDoneCh   = make(chan struct{})
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/bridge/poll":
			q := r.URL.Query()
			mu.Lock()
			pollQueries = append(pollQueries, map[string]string{
				"name":        q.Get("name"),
				"root":        q.Get("root"),
				"allow_exec":  q.Get("allow_exec"),
				"batch":       q.Get("batch"),
				"ephemeral":   q.Get("ephemeral"),
				"acp_id":      q.Get("acp_id"),
				"delegate_to": q.Get("delegate_to"),
				"wait":        q.Get("wait"),
			})
			mu.Unlock()

			if q.Get("wait") == "0" {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			if dispatchedOnce.CompareAndSwap(false, true) {
				_, _ = w.Write([]byte(`{
					"items": [
						{"call_id": "c1", "tool": "workpc_read_file", "args": {"path": "hello.txt"}},
						{"call_id": "c2", "tool": "workpc_write_file", "args": {"path": "sub/new.txt", "content": "written"}}
					]
				}`))
				return
			}
			<-r.Context().Done()
		case "/api/bridge/result":
			var res map[string]any
			_ = json.NewDecoder(r.Body).Decode(&res)
			mu.Lock()
			cid, _ := res["call_id"].(string)
			results[cid] = res
			if len(results) == 2 {
				select {
				case <-resultDoneCh:
				default:
					close(resultDoneCh)
				}
			}
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
		case "/api/bridge/disconnect":
			if r.Method == http.MethodPost {
				// 触发 405 验证自动回退 DELETE
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
			if r.Method == http.MethodDelete && r.URL.Query().Get("acp_id") == "acp-b1" {
				disconnectHit.Store(true)
			}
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
		MachineName:   "test-mac",
		Shell:         "auto",
	}
	b := NewLocalBridge(cfg, ws1, io.Discard)
	b.EnsureAttached(context.Background(), "acp-b1", ws1, 2*time.Second)

	select {
	case <-resultDoneCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting bridge batch results")
	}

	// 热切换到 ws2
	b.EnsureAttached(context.Background(), "acp-b1", ws2, time.Second)
	if b.Root() != ws2 {
		t.Fatalf("Root after switch = %q, want %q", b.Root(), ws2)
	}

	b.Stop(true)
	if !disconnectHit.Load() {
		t.Fatal("expected disconnect request on Stop(true)")
	}

	mu.Lock()
	defer mu.Unlock()
	if results["c1"]["ok"] != true || !strings.Contains(results["c1"]["output"].(string), "bridge-ok") {
		t.Fatalf("unexpected c1 result: %+v", results["c1"])
	}
	if results["c2"]["ok"] != true {
		t.Fatalf("unexpected c2 result: %+v", results["c2"])
	}
	if len(pollQueries) == 0 || pollQueries[0]["delegate_to"] != "win-worker" || pollQueries[0]["batch"] != "1" || pollQueries[0]["acp_id"] != "acp-b1" {
		t.Fatalf("unexpected initial poll query: %+v", pollQueries)
	}

	// 测试 401 鉴权失败停止
	srv401 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
	}))
	defer srv401.Close()
	var errOut bytes.Buffer
	b401 := NewLocalBridge(&Config{BaseURL: srv401.URL, Token: "bad-token", BridgeEnabled: true}, ws1, &errOut)
	b401.EnsureAttached(context.Background(), "acp-401", ws1, time.Second)
	b401.Stop(false)
	if !strings.Contains(errOut.String(), "401") {
		t.Fatalf("expected 401 message in stderr, got %q", errOut.String())
	}
}

func TestWorkPCToolsAllNine(t *testing.T) {
	root := t.TempDir()
	ctx := context.Background()
	tctx := ToolExecContext{
		Root:      root,
		AllowExec: true,
		ShellName: "sh",
		ShellExe:  "/bin/sh",
	}
	if runtime.GOOS == "windows" {
		tctx.ShellName = "cmd"
		tctx.ShellExe = ""
	}

	// 1. workpc_write_file
	ok, out := ExecuteTool(ctx, tctx, "workpc_write_file", map[string]any{
		"path":    "dir/sample.txt",
		"content": "line1\nline2\nline3\n",
	})
	if !ok || !strings.Contains(out, "dir/sample.txt") {
		t.Fatalf("write_file failed: ok=%v out=%s", ok, out)
	}
	// overwrite=false 应失败
	ok, _ = ExecuteTool(ctx, tctx, "workpc_write_file", map[string]any{
		"path":      "dir/sample.txt",
		"content":   "dup",
		"overwrite": false,
	})
	if ok {
		t.Fatal("expected overwrite=false to fail on existing file")
	}
	// append=true
	ok, _ = ExecuteTool(ctx, tctx, "workpc_write_file", map[string]any{
		"path":    "dir/sample.txt",
		"content": "line4\n",
		"append":  true,
	})
	if !ok {
		t.Fatal("append write_file failed")
	}

	// 忽略目录与二进制文件准备
	_ = os.MkdirAll(filepath.Join(root, ".git"), 0o755)
	_ = os.WriteFile(filepath.Join(root, ".git", "config"), []byte("line2"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "img.png"), []byte{0x89, 0x50, 0x4e, 0x47, 0x00, 0x01}, 0o644)

	// GB18030 文件与 CRLF 文件
	gbBytes, _ := simplifiedchinese.GB18030.NewEncoder().Bytes([]byte("中文第一行\r\n中文第二行\r\n"))
	_ = os.WriteFile(filepath.Join(root, "gb.txt"), gbBytes, 0o644)

	// 2. workpc_list_dir
	ok, out = ExecuteTool(ctx, tctx, "workpc_list_dir", map[string]any{"path": ".", "depth": 2})
	if !ok || !strings.Contains(out, "dir/sample.txt") || strings.Contains(out, ".git") {
		t.Fatalf("list_dir unexpected: ok=%v out=%s", ok, out)
	}

	// 3. workpc_find_files
	ok, out = ExecuteTool(ctx, tctx, "workpc_find_files", map[string]any{"pattern": "*.txt"})
	if !ok || !strings.Contains(out, "dir/sample.txt") || !strings.Contains(out, "gb.txt") {
		t.Fatalf("find_files unexpected: ok=%v out=%s", ok, out)
	}

	// 4. workpc_grep
	ok, out = ExecuteTool(ctx, tctx, "workpc_grep", map[string]any{"pattern": "中文第.*行", "regex": true})
	if !ok || !strings.Contains(out, "gb.txt:1: 中文第一行") {
		t.Fatalf("grep unexpected: ok=%v out=%s", ok, out)
	}
	// 超长行截断 >240
	_ = os.WriteFile(filepath.Join(root, "longline.txt"), []byte("PREFIX_"+strings.Repeat("a", 300)), 0o644)
	ok, out = ExecuteTool(ctx, tctx, "workpc_grep", map[string]any{"pattern": "PREFIX_", "glob": "*.txt"})
	if !ok || !strings.Contains(out, "...") {
		t.Fatalf("grep long line truncation failed: ok=%v out=%s", ok, out)
	}

	// 5. workpc_read_file (GB18030 + 二进制拒绝 + 40KB 截断)
	ok, out = ExecuteTool(ctx, tctx, "workpc_read_file", map[string]any{"path": "gb.txt", "start_line": 1, "end_line": 2})
	if !ok || !strings.Contains(out, "encoding=gb18030") || !strings.Contains(out, "2: 中文第二行") {
		t.Fatalf("read_file gb18030 failed: ok=%v out=%s", ok, out)
	}
	ok, _ = ExecuteTool(ctx, tctx, "workpc_read_file", map[string]any{"path": "img.png"})
	if ok {
		t.Fatal("expected binary read_file to fail")
	}
	var bigLines strings.Builder
	for i := 0; i < 600; i++ {
		bigLines.WriteString(strings.Repeat("X", 100) + "\n")
	}
	_ = os.WriteFile(filepath.Join(root, "big.txt"), []byte(bigLines.String()), 0o644)
	ok, out = ExecuteTool(ctx, tctx, "workpc_read_file", map[string]any{"path": "big.txt", "start_line": 1, "end_line": 600})
	if !ok || !strings.Contains(out, "40KB 上限截断") {
		t.Fatalf("expected 40KB truncation, got ok=%v len=%d", ok, len(out))
	}

	// 6. workpc_edit_file (保留 CRLF 与 GB18030)
	ok, out = ExecuteTool(ctx, tctx, "workpc_edit_file", map[string]any{
		"path":        "gb.txt",
		"target":      "中文第一行\n中文第二行",
		"replacement": "中文第一行\n已替换行",
	})
	if !ok || !strings.Contains(out, "编码=gb18030") {
		t.Fatalf("edit_file failed: ok=%v out=%s", ok, out)
	}
	rawEdited, _ := os.ReadFile(filepath.Join(root, "gb.txt"))
	decEdited, _ := simplifiedchinese.GB18030.NewDecoder().Bytes(rawEdited)
	if string(decEdited) != "中文第一行\r\n已替换行\r\n" {
		t.Fatalf("expected CRLF + GB18030 preserved, got %q", string(decEdited))
	}

	// 7. workpc_run_command: 脱敏 *TOKEN*、截断 32KB、allowExec=false
	cmdCtx := tctx
	cmdCtx.BaseEnv = append(os.Environ(),
		"AGY_ACP_TOKEN=secret-1",
		"AGY_MCP_TOKEN=secret-2",
		"REMOTE_ACP_TOKEN=secret-3",
		"ALMA_REMOTE_ACP_TOKEN=secret-4",
		"SAFE_KEEP_VAR=visible-ok",
	)
	if runtime.GOOS != "windows" {
		ok, out = ExecuteTool(ctx, cmdCtx, "workpc_run_command", map[string]any{
			"command": `printf '%s|%s|%s|%s|%s' "$AGY_ACP_TOKEN" "$AGY_MCP_TOKEN" "$REMOTE_ACP_TOKEN" "$ALMA_REMOTE_ACP_TOKEN" "$SAFE_KEEP_VAR"`,
		})
		if !ok || !strings.Contains(out, "||||visible-ok") {
			t.Fatalf("token stripping failed: ok=%v out=%s", ok, out)
		}
		ok, out = ExecuteTool(ctx, cmdCtx, "workpc_run_command", map[string]any{
			"command": `head -c 40000 /dev/zero | tr '\0' 'A'`,
		})
		if !ok || !strings.Contains(out, "32KB") {
			t.Fatalf("command output 32KB truncation failed: ok=%v len=%d", ok, len(out))
		}
	}
	noExecCtx := tctx
	noExecCtx.AllowExec = false
	if ok, _ := ExecuteTool(ctx, noExecCtx, "workpc_run_command", map[string]any{"command": "echo hi"}); ok {
		t.Fatal("expected AllowExec=false to reject command")
	}

	// 8 & 9. workpc_alma_task & workpc_alma_task_output
	var (
		taskPayload       map[string]any
		taskOutputPayload map[string]any
	)
	almaSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/threads/thread-1":
			_, _ = w.Write([]byte(`{"thread":{"model":"acp-remote:gemini-helium"}}`))
		case "/api/settings":
			_, _ = w.Write([]byte(`{"agents":{"profiles":[{"id":"developer","model":"acp-remote:gemini-4-neon","enabled":true}]}}`))
		case "/api/providers":
			_, _ = w.Write([]byte(`[{"id":"acp-remote","type":"acp"}]`))
		case "/api/tools/invoke":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["name"] == "Task" {
				taskPayload = body
				_, _ = w.Write([]byte(`{"result":{"task_id":"t-99","status":"running"}}`))
				return
			}
			if body["name"] == "TaskOutput" {
				taskOutputPayload = body
				_, _ = w.Write([]byte(`{"result":{"status":"completed","output":"done"}}`))
				return
			}
			http.NotFound(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	defer almaSrv.Close()

	almaCtx := tctx
	almaCtx.AlmaAPIURL = almaSrv.URL
	almaCtx.AlmaThreadID = "thread-1"
	ok, out = ExecuteTool(ctx, almaCtx, "workpc_alma_task", map[string]any{
		"description":        "运行子任务",
		"prompt":             "检查仓库",
		"model":              "gemini-4-neon@xhigh",
		"run_in_background":  true,
		"_acp_tool_call_id":  "call-parent-1",
	})
	if !ok || !strings.Contains(out, `"t-99"`) {
		t.Fatalf("workpc_alma_task failed: ok=%v out=%s", ok, out)
	}
	taskArgs, _ := taskPayload["args"].(map[string]any)
	taskContext, _ := taskPayload["context"].(map[string]any)
	if taskArgs["agent_id"] != "developer" || taskArgs["reasoning_effort"] != "xhigh" || taskContext["toolCallId"] != "call-parent-1" {
		t.Fatalf("unexpected Task payload: %+v", taskPayload)
	}

	ok, out = ExecuteTool(ctx, almaCtx, "workpc_alma_task_output", map[string]any{
		"task_id": "t-99",
		"block":   false,
		"timeout": 5000,
	})
	if !ok || !strings.Contains(out, `"completed"`) {
		t.Fatalf("workpc_alma_task_output failed: ok=%v out=%s", ok, out)
	}
	outArgs, _ := taskOutputPayload["args"].(map[string]any)
	if outArgs["task_id"] != "t-99" || outArgs["block"] != false {
		t.Fatalf("unexpected TaskOutput payload: %+v", taskOutputPayload)
	}

	// 验证取消超时可终止子进程树且不挂起
	if runtime.GOOS != "windows" {
		killCtx, cancelKill := context.WithTimeout(ctx, 120*time.Millisecond)
		defer cancelKill()
		ok, out = ExecuteTool(killCtx, cmdCtx, "workpc_run_command", map[string]any{
			"command": "sleep 10",
		})
		if ok || !strings.Contains(out, "deadline") {
			t.Fatalf("expected context deadline exceeded on sleep, got ok=%v out=%q", ok, out)
		}
	}
}
