package workspaces

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/routetest"
)

// commitMessagePrompt.ts: the description's language is Settings → Git's,
// English when unset or unknown; type and scope stay English keywords.
func TestCommitMessageLanguage(t *testing.T) {
	en := commitMessageInstructions("")
	if !strings.Contains(en, "\n- Write the description in English\n- Use imperative mood") {
		t.Fatalf("en = %q", en)
	}
	if commitMessageInstructions("xx") != en || commitMessageInstructions("en") != en {
		t.Fatal("unknown and en are English")
	}
	zh := commitMessageInstructions("zh")
	if !strings.Contains(zh, `- Write the description in Simplified Chinese; keep the type and scope as the English keywords (e.g. "fix(auth): …" followed by Simplified Chinese text)`) {
		t.Fatalf("zh = %q", zh)
	}

	db := routetest.DB(t, `CREATE TABLE app_settings (id TEXT PRIMARY KEY, settings_data TEXT NOT NULL, created_at TEXT, updated_at TEXT)`)
	ctx := context.Background()
	if got := commitMessageLanguage(ctx, db); got != "" {
		t.Fatalf("no row = %q", got)
	}
	if got := commitMessageLanguage(ctx, (*sql.DB)(nil)); got != "" {
		t.Fatalf("nil db = %q", got)
	}
	for raw, want := range map[string]string{
		`{"git":{"commitMessageLanguage":"ja"}}`: "ja",
		`{"git":{"commitMessageLanguage":5}}`:    "",
		`{"git":"x","language":"zh"}`:            "",
		`{"language":"zh"}`:                      "",
		`not json`:                               "",
	} {
		if _, err := db.Exec(`INSERT OR REPLACE INTO app_settings (id, settings_data) VALUES ('default', ?)`, raw); err != nil {
			t.Fatal(err)
		}
		if got := commitMessageLanguage(ctx, db); got != want {
			t.Errorf("%s = %q, want %q", raw, got, want)
		}
	}
}
