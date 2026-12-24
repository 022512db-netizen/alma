package server

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/routetest"
)

// TestG357GaugeCompactWindow: acpCompactWindowFor — only a Claude Code ACP
// provider has one, only under the context window; odd rows ask Node.
func TestG357GaugeCompactWindow(t *testing.T) {
	db := routetest.DB(t, `
CREATE TABLE providers (id TEXT PRIMARY KEY, name TEXT, type TEXT, models TEXT, available_models TEXT, api_key TEXT, base_url TEXT,
 api_version TEXT, is_response_api INTEGER, use_max_completion_tokens INTEGER, custom_headers TEXT, image_generation_mode TEXT,
 api_format TEXT, acp_command TEXT, acp_args TEXT, acp_env TEXT, acp_mcp_server_ids TEXT, acp_auth_method_id TEXT,
 acp_api_provider_id TEXT, acp_model_mapping TEXT, copilot_account_id TEXT, icon TEXT, key_routes TEXT, enabled INTEGER,
 created_at TEXT, updated_at TEXT);
INSERT INTO providers (id, name, type, acp_command, acp_args, models, available_models, api_key, enabled, created_at, updated_at) VALUES
 ('cc', 'C', 'acp', 'npx', '["-y","@zed-industries/claude-agent-acp"]', '[]', '[]', '', 1, 'c', 'u'),
 ('set', 'S', 'acp', 'claude-code-acp', NULL, '[]', '[{"id":"opus","capabilityOverrides":{"contextWindow":900000}}]', '', 1, 'c', 'u'),
 ('cx', 'X', 'acp', 'codex-acp', NULL, '[]', '[]', '', 1, 'c', 'u'),
 ('up', 'U', 'ACP', 'claude-code-acp', NULL, '[]', '[]', '', 1, 'c', 'u'),
 ('oa', 'O', 'openai', NULL, NULL, '[]', '[]', '', 1, 'c', 'u'),
 ('odd', 'D', 'acp', 'claude-code-acp', '[1]', '[]', '[]', '', 1, 'c', 'u');
CREATE TABLE chat_threads (id TEXT PRIMARY KEY, metadata TEXT);
INSERT INTO chat_threads VALUES ('own', '{"contextWindows":{"cc:opus":900000}}'), ('auto', '{"contextWindows":{"set:opus":0}}');
`)
	home := t.TempDir()
	conf := t.TempDir()
	if err := os.WriteFile(filepath.Join(conf, "settings.json"), []byte(`{"autoCompactWindow":500000}`), 0o644); err != nil {
		t.Fatal(err)
	}
	s := &Server{nodeEnv: []string{"HOME=" + home, "USERPROFILE=" + home, "CLAUDE_CONFIG_DIR=" + conf}}
	ctx := context.Background()
	for _, c := range []struct {
		id     string
		window float64
		want   float64
		asks   bool
	}{
		{"cc", 1_000_000, 500000, false},
		{"cc", 500000, 0, false}, // not under the window
		{"cc", 0, 0, false},
		{"set", 900_000, 0, false}, // the window set on the model is held, not settings.json's
		{"cx", 1_000_000, 0, false},
		{"up", 1_000_000, 0, false}, // type !== 'acp' is exact
		{"oa", 1_000_000, 0, false},
		{"gone", 1_000_000, 0, false},
		{"odd", 1_000_000, 0, true},
	} {
		got, why := s.gaugeCompactWindow(ctx, db, "", c.id, "opus", c.window)
		if got != c.want || (why != "") != c.asks {
			t.Errorf("%s %v: %v %q", c.id, c.window, got, why)
		}
	}
	// A window set for the chat is held like the model's; automatic for the
	// chat gives the settings their say again.
	if got, why := s.gaugeCompactWindow(ctx, db, "own", "cc", "opus", 900_000); got != 0 || why != "" {
		t.Errorf("the chat's own window: %v %q", got, why)
	}
	if got, why := s.gaugeCompactWindow(ctx, db, "auto", "set", "opus", 1_000_000); got != 500000 || why != "" {
		t.Errorf("automatic for the chat: %v %q", got, why)
	}
	// No home in Node's env: Node's homedir is not ours to guess.
	s = &Server{nodeEnv: []string{"CLAUDE_CONFIG_DIR=" + conf}}
	if _, why := s.gaugeCompactWindow(ctx, db, "", "cc", "opus", 1_000_000); why == "" {
		t.Fatal("no home")
	}
}
