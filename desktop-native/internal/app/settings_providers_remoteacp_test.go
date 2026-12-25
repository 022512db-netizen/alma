package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// TestProvRemoteACPHelpers 验证远程 ACP 配置识别、旧环境变量兼容回显与防冲突保存载荷。
func TestProvRemoteACPHelpers(t *testing.T) {
	legacy := &api.ProvConfig{
		ID:         "mxoaehl4ju0sj7xv3sq",
		Name:       "苍穹 · AGY ACP 1.1",
		Type:       "acp",
		AcpCommand: "remote-acp",
		APIKey:     "acp-provider",
		AcpEnv: map[string]string{
			"AGY_ACP_URL":      "https://acp.example.com",
			"AGY_ACP_TOKEN":    "tok-secret-123",
			"REMOTE_ACP_SHELL": "zsh",
		},
	}
	if !provIsRemoteACP(legacy) {
		t.Fatal("expected legacy remote-acp provider to be detected as remote")
	}
	if got := provRemoteACPURL(legacy); got != "https://acp.example.com" {
		t.Fatalf("provRemoteACPURL = %q, want https://acp.example.com", got)
	}
	if got := provRemoteACPToken(legacy); got != "tok-secret-123" {
		t.Fatalf("provRemoteACPToken = %q, want tok-secret-123", got)
	}

	patchURL, nextURL, nextEnv, nextCmd := provRemoteACPPatchURL(legacy, "https://New.Example.com/ ")
	if nextURL != "https://new.example.com" || nextCmd != "remote-acp" {
		t.Fatalf("unexpected url patch result: url=%q cmd=%q", nextURL, nextCmd)
	}
	if patchURL["baseURL"] != "https://new.example.com" {
		t.Fatalf("patch baseURL = %v, want https://new.example.com", patchURL["baseURL"])
	}
	if _, exists := nextEnv["AGY_ACP_URL"]; exists {
		t.Fatal("expected legacy AGY_ACP_URL to be stripped")
	}
	if nextEnv["AGY_ACP_TOKEN"] != "tok-secret-123" || nextEnv["REMOTE_ACP_SHELL"] != "zsh" {
		t.Fatalf("expected unrelated env vars preserved, got %#v", nextEnv)
	}

	patchKey, nextKey, nextEnv2, _ := provRemoteACPPatchToken(legacy, "  new-token-999  ")
	if nextKey != "new-token-999" || patchKey["apiKey"] != "new-token-999" {
		t.Fatalf("unexpected token patch result: key=%q patch=%#v", nextKey, patchKey)
	}
	if _, exists := nextEnv2["AGY_ACP_TOKEN"]; exists {
		t.Fatal("expected legacy AGY_ACP_TOKEN to be stripped")
	}
	if nextEnv2["AGY_ACP_URL"] != "https://acp.example.com" || nextEnv2["REMOTE_ACP_SHELL"] != "zsh" {
		t.Fatalf("expected non-token env vars preserved, got %#v", nextEnv2)
	}

	localCmd := &api.ProvConfig{
		ID:         "local-1",
		Type:       "acp",
		AcpCommand: "claude-code-acp",
		BaseURL:    "https://should-not-flip-local.example.com",
	}
	if provIsRemoteACP(localCmd) {
		t.Fatal("local claude-code-acp command must not be treated as remote ACP")
	}

	body := provRemoteACPCreateBody("  远程节点  ", "https://ACP.Example.com/", "  sk-test  ")
	if body["acpCommand"] != "remote-acp" || body["baseURL"] != "https://acp.example.com" || body["apiKey"] != "sk-test" || body["name"] != "远程节点" {
		t.Fatalf("unexpected create body: %#v", body)
	}
}

// TestProvNormalizeRemoteACPURL 验证远程 ACP 地址的协议与格式校验。
func TestProvNormalizeRemoteACPURL(t *testing.T) {
	valid := map[string]string{
		"https://acp.example.com/":       "https://acp.example.com",
		"HTTP://127.0.0.1:8787/acp/":     "http://127.0.0.1:8787/acp",
		"  https://ACP.Test.IO:443/v1  ": "https://acp.test.io:443/v1",
	}
	for in, want := range valid {
		got, ok := provNormalizeRemoteACPURL(in)
		if !ok || got != want {
			t.Errorf("provNormalizeRemoteACPURL(%q) = (%q, %v), want (%q, true)", in, got, ok, want)
		}
	}
	for _, bad := range []string{"", "ftp://a.com", "not-a-url", "https://a.com?x=1", "https://user:pass@a.com"} {
		if got, ok := provNormalizeRemoteACPURL(bad); ok {
			t.Errorf("provNormalizeRemoteACPURL(%q) unexpectedly accepted as %q", bad, got)
		}
	}
}
