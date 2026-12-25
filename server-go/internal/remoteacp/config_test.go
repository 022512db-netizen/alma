package remoteacp

import (
	"reflect"
	"testing"
)

func TestIsBuiltinRemoteCommand(t *testing.T) {
	cases := []struct {
		cmd  string
		want bool
	}{
		{"remote-acp", true},
		{"alma-remote-acp", true},
		{"agy-remote", true},
		{"agy-remote-acp", true},
		{InternalCommand, true},
		{"/usr/local/bin/REMOTE-ACP", true},
		{`C:\Tools\alma-remote-acp.exe`, true},
		{`D:\bin\Agy-Remote.CMD`, true},
		{`/opt/agy-remote-acp.ps1`, true},
		{"agy", false},
		{"agy-acp", false},
		{"python", false},
		{"python3", false},
		{"", false},
	}
	for _, tc := range cases {
		if got := IsBuiltinRemoteCommand(tc.cmd); got != tc.want {
			t.Fatalf("IsBuiltinRemoteCommand(%q) = %v, want %v", tc.cmd, got, tc.want)
		}
	}
}

func TestResolveProviderConfigPriorityAndConditions(t *testing.T) {
	// Python 旧脚本必须返回 false
	if cfg, ok := ResolveProviderConfig("python3", []string{"agy_acp_v11.py"}, "https://remote.example.com", "test-token", map[string]string{
		"REMOTE_ACP_URL":   "https://env.example.com",
		"REMOTE_ACP_TOKEN": "test-token-env",
	}); ok || cfg != nil {
		t.Fatalf("expected python command to return (nil, false), got %+v", cfg)
	}

	// 占位符 acp-provider 不应触发
	if cfg, ok := ResolveProviderConfig("", nil, "https://remote.example.com", "acp-provider", nil); ok || cfg != nil {
		t.Fatalf("expected placeholder apiKey acp-provider to be rejected, got %+v", cfg)
	}

	// 非法 URL 不应触发
	if cfg, ok := ResolveProviderConfig(InternalCommand, nil, "ftp://bad.example.com", "test-token", nil); ok || cfg != nil {
		t.Fatalf("expected invalid URL scheme to be rejected, got %+v", cfg)
	}

	// 环境变量优先级: REMOTE_ACP_* > AGY_ACP_* > ALMA_REMOTE_ACP_* > baseURL/apiKey
	cfg, ok := ResolveProviderConfig(
		"agy",
		[]string{"--no-exec", "--shell=bash"},
		"https://base.example.com/",
		"test-apikey",
		map[string]string{
			"REMOTE_ACP_URL":        "https://p1.example.com/",
			"AGY_ACP_URL":           "https://p2.example.com",
			"ALMA_REMOTE_ACP_URL":   "https://p3.example.com",
			"AGY_ACP_TOKEN":         "test-agy-token",
			"ALMA_REMOTE_ACP_TOKEN": "test-alma-token",
			"ALMA_REMOTE_ACP_MODEL": "gemini-helium",
			"ALMA_REMOTE_ACP_EFFORT": "HIGH",
		},
	)
	if !ok || cfg == nil {
		t.Fatal("expected agy with valid remote URL+token to resolve")
	}
	if cfg.BaseURL != "https://p1.example.com" {
		t.Fatalf("BaseURL = %q, want https://p1.example.com", cfg.BaseURL)
	}
	if cfg.Token != "test-agy-token" {
		t.Fatalf("Token = %q, want test-agy-token", cfg.Token)
	}
	if cfg.AllowExec {
		t.Fatal("expected --no-exec to set AllowExec=false")
	}
	if cfg.Shell != "bash" {
		t.Fatalf("Shell = %q, want bash", cfg.Shell)
	}
	if cfg.DefaultModel != "gemini-helium" || cfg.DefaultEffort != "high" {
		t.Fatalf("unexpected defaults: model=%q effort=%q", cfg.DefaultModel, cfg.DefaultEffort)
	}

	// 空命令 + baseURL + apiKey 也可直接解析
	cfg2, ok2 := ResolveProviderConfig("", nil, "http://127.0.0.1:8080/", "test-token", nil)
	if !ok2 || cfg2.BaseURL != "http://127.0.0.1:8080" || !cfg2.BridgeEnabled || !cfg2.AutoApprove || cfg2.CoalesceMS != 120 {
		t.Fatalf("unexpected default config: ok=%v cfg=%+v", ok2, cfg2)
	}
}

func TestConfigToEnvAndResolveFromEnvRoundTrip(t *testing.T) {
	in := &Config{
		BaseURL:       "https://acp.example.com/sub/",
		Token:         "test-token-123",
		Protocol:      "agy-http-sse",
		BridgeEnabled: false,
		AllowExec:     false,
		MachineName:   "dev-box",
		Shell:         "git-bash",
		AutoApprove:   false,
		CoalesceMS:    45,
		FixedRoot:     "/tmp/work",
		TargetMachine: "win-node",
		DefaultModel:  "gemini-4-neon",
		DefaultEffort: "xhigh",
		RequireModel:  true,
	}

	envMap := ConfigToEnv(in)
	envSlice := make([]string, 0, len(envMap)+5)
	for k, v := range envMap {
		if v != nil {
			envSlice = append(envSlice, k+"="+*v)
		}
	}
	envSlice = append(envSlice,
		"ALMA_THREAD_ID=thread-1",
		"ALMA_MESSAGE_ID=msg-2",
		"ALMA_PARENT_TOOL_CALL_ID=call-3",
		"ALMA_PORT=9123",
		"ALMA_WORKSPACE_PATH=/tmp/ws",
	)

	out, ok := ResolveConfigFromEnv(envSlice)
	if !ok || out == nil {
		t.Fatal("expected ResolveConfigFromEnv to succeed")
	}
	want := &Config{
		BaseURL:              "https://acp.example.com/sub",
		Token:                "test-token-123",
		Protocol:             "agy-http-sse",
		BridgeEnabled:        false,
		AllowExec:            false,
		MachineName:          "dev-box",
		Shell:                "git-bash",
		AutoApprove:          false,
		CoalesceMS:           45,
		FixedRoot:            "/tmp/work",
		TargetMachine:        "win-node",
		DefaultModel:         "gemini-4-neon",
		DefaultEffort:        "xhigh",
		RequireModel:         true,
		NativeActivity:       true,
		AlmaAPIURL:           "http://127.0.0.1:9123",
		AlmaThreadID:         "thread-1",
		AlmaMessageID:        "msg-2",
		AlmaParentToolCallID: "call-3",
		AlmaWorkspacePath:    "/tmp/ws",
	}
	if !reflect.DeepEqual(out, want) {
		t.Fatalf("round-trip mismatch:\n got: %+v\nwant: %+v", out, want)
	}
}
