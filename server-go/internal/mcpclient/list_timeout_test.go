package mcpclient

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// A hub with hundreds of tools can take most of a minute to answer
// tools/list (X: @yulynnlynn: 535 tools, ~45s). Alma gave up after 15s.

// serveHubMCP is MCP_TEST_SERVER=hub: MCP_TEST_TOOLS tools over
// MCP_TEST_PAGES pages of tools/list (nextCursor), each page answered after
// MCP_TEST_LIST_DELAY, and initialize after MCP_TEST_INIT_DELAY.
func serveHubMCP() {
	envInt := func(k string, def int) int {
		if n, err := strconv.Atoi(os.Getenv(k)); err == nil {
			return n
		}
		return def
	}
	envDur := func(k string) time.Duration {
		d, _ := time.ParseDuration(os.Getenv(k))
		return d
	}
	nTools, nPages := envInt("MCP_TEST_TOOLS", 3), envInt("MCP_TEST_PAGES", 1)
	listDelay, initDelay := envDur("MCP_TEST_LIST_DELAY"), envDur("MCP_TEST_INIT_DELAY")
	perPage := (nTools + nPages - 1) / nPages

	in := bufio.NewScanner(os.Stdin)
	in.Buffer(make([]byte, 1<<20), 1<<20)
	for in.Scan() {
		var msg struct {
			ID     any    `json:"id"`
			Method string `json:"method"`
			Params struct {
				Cursor string `json:"cursor"`
			} `json:"params"`
		}
		if json.Unmarshal(in.Bytes(), &msg) != nil || msg.ID == nil {
			continue
		}
		var result any
		switch msg.Method {
		case "initialize":
			time.Sleep(initDelay)
			result = map[string]any{
				"protocolVersion": "2025-06-18",
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo":      map[string]any{"name": "hub", "version": "1"},
			}
		case "tools/list":
			time.Sleep(listDelay)
			page, _ := strconv.Atoi(strings.TrimPrefix(msg.Params.Cursor, "page-"))
			tools := []any{}
			for i := page * perPage; i < nTools && i < (page+1)*perPage; i++ {
				tools = append(tools, map[string]any{"name": fmt.Sprintf("tool_%d", i), "inputSchema": map[string]any{"type": "object"}})
			}
			r := map[string]any{"tools": tools}
			if page+1 < nPages {
				r["nextCursor"] = fmt.Sprintf("page-%d", page+1)
			}
			result = r
		default:
			b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "error": map[string]any{"code": -32601, "message": "Method not found"}})
			os.Stdout.Write(append(b, '\n'))
			continue
		}
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": result})
		os.Stdout.Write(append(b, '\n'))
	}
}

func hubStatus(t *testing.T, m *Manager, name string) ServerState {
	t.Helper()
	for _, s := range m.View().Servers {
		if s.Name == name {
			return s
		}
	}
	t.Fatalf("no server %q", name)
	return ServerState{}
}

func lastError(s ServerState) string {
	if s.LastError == nil {
		return ""
	}
	return *s.LastError
}

func TestStartupTimeoutSec(t *testing.T) {
	for _, tc := range []struct {
		cfg  string
		want float64
		ok   bool
	}{
		{`{"command":"x"}`, 0, false},
		{`{"command":"x","startupTimeoutSec":90}`, 90, true},
		{`{"url":"https://h/mcp","startupTimeoutSec":1.5}`, 1.5, true},
		{`{"command":"x","startup_timeout_sec":45}`, 45, true},
		{`{"command":"x","startupTimeoutSec":30,"startup_timeout_sec":45}`, 30, true},
		{`{"command":"x","startupTimeoutSec":"soon","startup_timeout_sec":45}`, 45, true},
		{`{"command":"x","startupTimeoutSec":0}`, 0, false},
		{`{"command":"x","startupTimeoutSec":-5}`, 0, false},
		{`{"command":"x","startupTimeoutSec":"90"}`, 0, false},
		{`{"command":"x","startupTimeoutSec":null}`, 0, false},
		{`{"command":"x","startupTimeoutSec":true}`, 0, false},
		{`{"command":"x","startupTimeoutSec":1e9}`, 86400, true},
	} {
		v, err := jsonx.Parse([]byte(tc.cfg))
		if err != nil {
			t.Fatal(err)
		}
		cfg, _ := jsonx.AsObject(v)
		got, ok := startupTimeoutSec(cfg)
		if got != tc.want || ok != tc.ok {
			t.Errorf("startupTimeoutSec(%s) = %v, %v; want %v, %v", tc.cfg, got, ok, tc.want, tc.ok)
		}
	}
	empty := jsonx.NewObject()
	if got := listSecs(empty); got != 120 {
		t.Errorf("default list timeout = %vs, want 120s (as electron/mcp-client.ts)", got)
	}
}

// TestSlowToolsListDefaultTimeout: a tools/list slower than the old 15s cap
// now succeeds with no config at all.
func TestSlowToolsListDefaultTimeout(t *testing.T) {
	if testing.Short() {
		t.Skip("waits 16s for a slow tools/list")
	}
	t.Parallel()
	m, _, _ := newTestManager(t, `{"mcpServers": {
  "hub": {"command": $EXE, "env": {"MCP_TEST_SERVER": "hub", "MCP_TEST_TOOLS": "535", "MCP_TEST_LIST_DELAY": "16s"}}
}}`)
	m.Initialize(context.Background())
	s := hubStatus(t, m, "hub")
	if !s.Initialized || len(s.Tools) != 535 {
		t.Errorf("hub: initialized=%v tools=%d lastError=%q", s.Initialized, len(s.Tools), lastError(s))
	}
}

func TestStartupTimeoutFromConfig(t *testing.T) {
	m, _, _ := newTestManager(t, `{"mcpServers": {
  "paged": {"command": $EXE, "startupTimeoutSec": 5, "env": {"MCP_TEST_SERVER": "hub", "MCP_TEST_TOOLS": "535", "MCP_TEST_PAGES": "3", "MCP_TEST_LIST_DELAY": "300ms"}},
  "short": {"command": $EXE, "startupTimeoutSec": 0.5, "env": {"MCP_TEST_SERVER": "hub", "MCP_TEST_LIST_DELAY": "3s"}},
  "codex": {"command": $EXE, "startup_timeout_sec": 1, "env": {"MCP_TEST_SERVER": "hub", "MCP_TEST_LIST_DELAY": "3s"}},
  "allPages": {"command": $EXE, "startupTimeoutSec": 1, "env": {"MCP_TEST_SERVER": "hub", "MCP_TEST_PAGES": "3", "MCP_TEST_LIST_DELAY": "400ms"}},
  "slowInit": {"command": $EXE, "startupTimeoutSec": 0.5, "env": {"MCP_TEST_SERVER": "hub", "MCP_TEST_INIT_DELAY": "3s"}}
}}`)
	start := time.Now()
	m.Initialize(context.Background())
	if d := time.Since(start); d > 10*time.Second {
		t.Errorf("Initialize took %v", d)
	}

	// Every page, all within the configured time.
	if s := hubStatus(t, m, "paged"); !s.Initialized || len(s.Tools) != 535 {
		t.Errorf("paged: initialized=%v tools=%d lastError=%q", s.Initialized, len(s.Tools), lastError(s))
	} else if name, _ := s.Tools[534].Val("name").(string); name != "tool_534" {
		t.Errorf("paged: last tool %q", name)
	}
	// The error names the configured seconds.
	for name, want := range map[string]string{
		"short":    "listTools timeout after 0.5s",
		"codex":    "listTools timeout after 1s",
		"allPages": "listTools timeout after 1s", // 3 pages × 400ms: the time covers them all
		"slowInit": "Connection timeout after 0.5s",
	} {
		if s := hubStatus(t, m, name); s.Initialized || lastError(s) != want {
			t.Errorf("%s: initialized=%v lastError=%q, want %q", name, s.Initialized, lastError(s), want)
		}
	}
}
