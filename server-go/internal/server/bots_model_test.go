package server

import (
	"context"
	"testing"

	"github.com/yetone/alma/server-go/internal/routetest"
)

// TestQualifyBotModel: a bot model saved by its bare id runs on the
// provider that has it (Discord: Pin).
func TestQualifyBotModel(t *testing.T) {
	db := routetest.DB(t, `CREATE TABLE providers (id TEXT PRIMARY KEY, models TEXT NOT NULL DEFAULT '[]',
		available_models TEXT NOT NULL DEFAULT '[]', api_key TEXT NOT NULL DEFAULT '', enabled INTEGER NOT NULL DEFAULT 1);
		INSERT INTO providers (id, models, available_models, api_key) VALUES
			('ollama1', '["deepseek-v4.1-flash:1214"]', '[{"id":"glm-5.4"}]', 'k'),
			('off', '["gone:1"]', '[]', 'k');
		UPDATE providers SET enabled = 0 WHERE id = 'off';`)
	ctx := context.Background()
	for in, want := range map[string]string{
		"deepseek-v4.1-flash:1214":         "ollama1:deepseek-v4.1-flash:1214",
		"glm-5.4":                          "ollama1:glm-5.4",
		"ollama1:deepseek-v4.1-flash:1214": "ollama1:deepseek-v4.1-flash:1214",
		"off:gone:1":                       "off:gone:1", // a provider's own id stays
		"gone:1":                           "gone:1",     // only a disabled provider has it
		"nobody:x":                         "nobody:x",
	} {
		if got := qualifyBotModel(ctx, db, in); got != want {
			t.Errorf("%s: got %s, want %s", in, got, want)
		}
	}
}
