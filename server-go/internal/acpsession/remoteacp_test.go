package acpsession

import (
	"testing"

	"github.com/yetone/alma/server-go/ai/acp"
	"github.com/yetone/alma/server-go/internal/remoteacp"
)

func TestRemoteAcpAndAgyInteraction(t *testing.T) {
	if !IsRemoteAcpCommand(remoteacp.InternalCommand) || !IsRemoteAcpCommand("remote-acp") || IsRemoteAcpCommand("claude-code-acp") {
		t.Fatal("IsRemoteAcpCommand mismatch")
	}
	cases := []struct {
		cmd  string
		args []string
		want bool
	}{
		{"agy", nil, true},
		{"/opt/homebrew/bin/agy-acp", nil, true},
		{"remote-acp", nil, true},
		{remoteacp.InternalCommand, nil, true},
		{"python3", []string{"-B", "-u", "/opt/bridge/agy_acp_v11.py"}, true},
		{"/usr/bin/python", []string{"-u", `C:\bridge\agy_acp_run_v11.py`}, true},
		{"python3.12", []string{"-B", "agy_acp_v11.py"}, true},
		{"python3", []string{"/opt/bridge/agy_acp_v11.py"}, false},
		{"python3", []string{"-u", "other.py"}, false},
		{"claude-code-acp", nil, false},
	}
	for _, tc := range cases {
		if got := IsAgyInteraction(tc.cmd, tc.args); got != tc.want {
			t.Errorf("IsAgyInteraction(%q, %v) = %v, want %v", tc.cmd, tc.args, got, tc.want)
		}
	}

	if got := NormalizeModelID(remoteacp.InternalCommand, "Gemini 2.5 Pro (High)"); got != "Gemini 2.5 Pro (High)" {
		t.Fatalf("NormalizeModelID remote = %q", got)
	}
	if got := NormalizeModelID("remote-acp", "Claude Sonnet 4"); got != "Claude Sonnet 4" {
		t.Fatalf("NormalizeModelID remote-acp = %q", got)
	}
	if got := NormalizeModelIDWithArgs("python3", []string{"-B", "-u", "/opt/agy_acp_v11.py"}, "Gemini 2.5 Pro (High)"); got != "Gemini 2.5 Pro (High)" {
		t.Fatalf("NormalizeModelIDWithArgs legacy = %q", got)
	}
	if got := NormalizeModelIDWithArgs("claude-code-acp", nil, "Default (recommended)"); got != "default" {
		t.Fatalf("NormalizeModelIDWithArgs claude = %q", got)
	}
	if ReplayBudgetBytes(IsAgyInteraction(remoteacp.InternalCommand, nil), "") != ReplayAgyPromptBytes {
		t.Fatal("remote acp should get agy byte budget")
	}
	if ReplayBudgetBytes(IsAgyInteraction("python3", []string{"-u", "agy_acp_run_v11.py"}), "") != ReplayAgyPromptBytes {
		t.Fatal("legacy py bridge should get agy byte budget")
	}

	// 远程伪命令不初始化本地磁盘子代理监听器
	m := NewManager(ManagerDeps{})
	s := &Session{Config: SessionConfig{Command: remoteacp.InternalCommand}}
	p := acp.NewProvider(acp.Settings{Command: remoteacp.InternalCommand})
	model := p.Call()
	m.Observe(s, model, UpdateHooks{})
	if s.agy != nil {
		t.Fatal("remote acp session must not start local agy subagent watcher")
	}
}
