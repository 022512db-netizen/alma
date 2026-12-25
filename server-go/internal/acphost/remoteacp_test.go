package acphost

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/ai/acp"
	"github.com/yetone/alma/server-go/internal/acpsession"
	"github.com/yetone/alma/server-go/internal/remoteacp"
)

// startMockRemoteACPServer 启动仅用于单测的内存远程 ACP HTTP/SSE 模拟服务。
func startMockRemoteACPServer(t *testing.T, wantToken string) *httptest.Server {
	t.Helper()
	var (
		mu       sync.Mutex
		nextID   int
		sessions = map[string]*mockSession{}
	)
	getSess := func(id string) *mockSession {
		mu.Lock()
		defer mu.Unlock()
		return sessions[id]
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+wantToken {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == "/api/acp/sessions" {
			mu.Lock()
			nextID++
			id := fmt.Sprintf("mock-%d", nextID)
			sessions[id] = &mockSession{}
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{"acp_id":%q}`, id)
			return
		}
		rest := strings.TrimPrefix(r.URL.Path, "/api/acp/sessions/")
		id, action, _ := strings.Cut(rest, "/")
		ms := getSess(id)
		if ms == nil {
			http.NotFound(w, r)
			return
		}
		switch {
		case r.Method == http.MethodGet && action == "events":
			ch := make(chan string, 32)
			ms.mu.Lock()
			backlog := append([]mockSSEEvent(nil), ms.history...)
			ms.subs = append(ms.subs, ch)
			ms.mu.Unlock()
			w.Header().Set("Content-Type", "text/event-stream")
			fl, _ := w.(http.Flusher)
			_, _ = fmt.Fprint(w, ": ready\n\n")
			for _, ev := range backlog {
				_, _ = fmt.Fprint(w, ev.data)
			}
			if fl != nil {
				fl.Flush()
			}
			for {
				select {
				case <-r.Context().Done():
					return
				case msg := <-ch:
					_, _ = fmt.Fprint(w, msg)
					if fl != nil {
						fl.Flush()
					}
				}
			}
		case r.Method == http.MethodPost && action == "send":
			var req struct {
				ID     any    `json:"id"`
				Method string `json:"method"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			w.WriteHeader(http.StatusAccepted)
			if req.ID == nil {
				return
			}
			var result any
			switch req.Method {
			case acp.MethodInitialize:
				result = map[string]any{
					"protocolVersion":   1,
					"agentCapabilities": map[string]any{},
					"authMethods":       []any{},
				}
			case "session/new":
				result = map[string]any{
					"sessionId": "rsess-" + id,
					"configOptions": []any{
						map[string]any{
							"id":           "model",
							"category":     "model",
							"currentValue": "ModelA",
							"options": []any{
								map[string]any{"value": "ModelA", "name": "Model A"},
								map[string]any{"value": "ModelB", "name": "Model B"},
							},
						},
					},
				}
			default:
				result = map[string]any{}
			}
			b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
			ms.broadcast("rpc", string(b))
		case r.Method == http.MethodDelete && action == "":
			ms.broadcast("closed", "{}")
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

type mockSSEEvent struct {
	seq  int
	data string
}

type mockSession struct {
	mu      sync.Mutex
	seq     int
	history []mockSSEEvent
	subs    []chan string
}

func (ms *mockSession) broadcast(event, data string) {
	ms.mu.Lock()
	ms.seq++
	msg := fmt.Sprintf("event: %s\nid: %d\ndata: %s\n\n", event, ms.seq, data)
	ms.history = append(ms.history, mockSSEEvent{seq: ms.seq, data: msg})
	targets := append([]chan string(nil), ms.subs...)
	ms.mu.Unlock()
	for _, ch := range targets {
		select {
		case ch <- msg:
		default:
		}
	}
}

func TestBuildTurnACPConfigRemoteACP(t *testing.T) {
	work := t.TempDir()
	home := t.TempDir()
	d := ConfigDeps{
		Port: 23001,
		MCPServer: func(_ context.Context, id string) (*acpsession.MCPServer, error) {
			if id == "m1" {
				return &acpsession.MCPServer{Name: "fs", Enabled: true, Config: map[string]any{"url": "http://127.0.0.1:9999/sse"}}, nil
			}
			return nil, nil
		},
		Workspace: func(context.Context, string) (string, []string) {
			return "ssh-host", []string{"/extra"}
		},
		Host: acpsession.Host{GOOS: "darwin", Home: home, Getenv: func(string) string { return "" }},
		Cwd:  func() string { return work },
	}
	val := func(m map[string]*string, k string) string {
		if v := m[k]; v != nil {
			return *v
		}
		return ""
	}
	ctx := context.Background()

	// 空 acpCommand + baseURL + apiKey
	pEmpty := g279Obj(t, `{"type":"acp","acpCommand":"","baseURL":"https://remote.example.test/","apiKey":"tok-demo","acpMcpServerIds":["m1"],
		"availableModels":[{"id":"ModelA","capabilityOverrides":{"contextWindow":128000}}]}`)
	c, err := BuildTurnACPConfig(ctx, d, pEmpty, "ModelA", work)
	if err != nil {
		t.Fatalf("empty cmd remote: %v", err)
	}
	if c.Command != remoteacp.InternalCommand || len(c.Args) != 0 || c.Remote != nil || c.CompactWindow != 128000 {
		t.Fatalf("unexpected remote config: %+v", c)
	}
	if c.Agent == nil || c.Agent.Command != remoteacp.InternalCommand {
		t.Fatalf("unexpected agent: %+v", c.Agent)
	}
	if val(c.APIProviderEnv, remoteacp.EnvURL) != "https://remote.example.test" || val(c.APIProviderEnv, remoteacp.EnvToken) != "tok-demo" {
		t.Fatalf("unexpected env: %v", c.APIProviderEnv)
	}
	if len(c.MCPServers) != 1 || len(c.AdditionalDirectories) != 1 {
		t.Fatalf("expected mcp & additional dirs, got %+v", c)
	}

	// remote-acp + acpEnv 自定义变量合并
	pBuiltin := g279Obj(t, `{"type":"acp","acpCommand":"remote-acp","acpEnv":{"REMOTE_ACP_URL":"https://r2.example.test/","REMOTE_ACP_TOKEN":"tok-2","EXTRA":"ok"}}`)
	c2, err := BuildTurnACPConfig(ctx, d, pBuiltin, "m", work)
	if err != nil {
		t.Fatalf("remote-acp: %v", err)
	}
	if c2.Command != remoteacp.InternalCommand || c2.Agent == nil || c2.Agent.Command != "remote-acp" {
		t.Fatalf("unexpected builtin config: %+v", c2)
	}
	if val(c2.APIProviderEnv, "EXTRA") != "ok" || val(c2.APIProviderEnv, remoteacp.EnvURL) != "https://r2.example.test" {
		t.Fatalf("unexpected merged env: %v", c2.APIProviderEnv)
	}

	// agy + 远程 AGY_ACP_URL/AGY_ACP_TOKEN
	pAgy := g279Obj(t, `{"type":"acp","acpCommand":"agy","acpEnv":{"AGY_ACP_URL":"https://agy.example.test","AGY_ACP_TOKEN":"tok-3","ALMA_REMOTE_ACP_TOKEN":""}}`)
	c3, err := BuildTurnACPConfig(ctx, d, pAgy, "m", work)
	if err != nil {
		t.Fatalf("agy remote: %v", err)
	}
	if c3.Command != remoteacp.InternalCommand || c3.Agent == nil || c3.Agent.Command != "agy" {
		t.Fatalf("unexpected agy remote config: %+v", c3)
	}
	if val(c3.APIProviderEnv, remoteacp.EnvToken) != "tok-3" {
		t.Fatalf("normalized token should win over empty user override, got %q", val(c3.APIProviderEnv, remoteacp.EnvToken))
	}

	// 本地不存在目录仍返回 AgentStartError
	var startErr *AgentStartError
	if _, err := BuildTurnACPConfig(ctx, d, pEmpty, "m", filepath.Join(work, "missing")); !errors.As(err, &startErr) {
		t.Fatalf("expected AgentStartError for missing dir, got %v", err)
	}

	// 旧 Python 桥接不被误判为内置远程 ACP
	pLegacy := g279Obj(t, `{"type":"acp","acpCommand":"python3","acpArgs":["-B","-u","/opt/agy_acp_v11.py"],"baseURL":"https://legacy.example.test","apiKey":"tok-legacy"}`)
	cLegacy, err := BuildTurnACPConfig(ctx, d, pLegacy, "m", work)
	if err != nil && !errors.Is(err, ErrConfigNode) {
		t.Fatalf("legacy python unexpected err: %v", err)
	}
	if cLegacy != nil && cLegacy.Command == remoteacp.InternalCommand {
		t.Fatal("legacy python bridge should not be routed to remoteacp.InternalCommand")
	}
}

func TestDefaultSpawnFuncAndRemoteProbeDiscover(t *testing.T) {
	// override 优先
	called := false
	override := func(string, []string, string, []string, io.Writer) (*acp.AgentProcess, error) {
		called = true
		return nil, errors.New("override")
	}
	if _, err := defaultSpawnFunc(override)(remoteacp.InternalCommand, nil, "", nil, nil); !called || err == nil || err.Error() != "override" {
		t.Fatalf("override not honored: called=%v err=%v", called, err)
	}

	srv := startMockRemoteACPServer(t, "tok-probe")
	h := New(Deps{
		Hooks:   &fakeHooks{},
		DB:      func() *sql.DB { return nil },
		APIPort: "23001",
		Stderr:  io.Discard,
		Log:     func(string, ...any) {},
		Manager: acpsession.ManagerDeps{
			Dispose:             func(s *acpsession.Session, _ bool) { s.Agent.Close() },
			ClaudeExecutableEnv: func(string, []string, map[string]*string) map[string]string { return nil },
			ListProcesses:       func() []acpsession.ProcessInfo { return nil },
			KillTurnCommands:    func(acpsession.TurnCommandPlan) int { return 0 },
			WriteTurnState:      func(string, acpsession.TurnState) {},
			RemoveTurnFile:      func(string) {},
			TurnDir:             filepath.Join(t.TempDir(), "turns"),
			CancelGrace:         10 * time.Millisecond,
			DisableAutoReaper:   true,
		},
	})
	t.Cleanup(h.CleanupAll)

	urlVal, tokVal, bridgeVal := srv.URL, "tok-probe", "0"
	launch := ProbeLaunch{
		AcpCommand: "remote-acp",
		Command:    remoteacp.InternalCommand,
		Args:       []string{},
		Cwd:        t.TempDir(),
		Launcher:   "local",
		Timeout:    5 * time.Second,
		APIEnv: map[string]*string{
			remoteacp.EnvURL:    &urlVal,
			remoteacp.EnvToken:  &tokVal,
			remoteacp.EnvBridge: &bridgeVal,
		},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	n, err := h.ProbeSession(ctx, launch)
	if err != nil || n != 2 {
		t.Fatalf("ProbeSession = %d, %v; want 2, nil", n, err)
	}
	raw, err := h.DiscoverSession(ctx, launch)
	if err != nil || !strings.Contains(string(raw), "ModelA") || !strings.Contains(string(raw), "ModelB") {
		t.Fatalf("DiscoverSession = %s, %v", raw, err)
	}
}
