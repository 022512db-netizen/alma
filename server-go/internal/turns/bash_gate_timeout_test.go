package turns

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/routetest"
)

// A slow tool model was cut off after 10 s and the command asked about,
// whatever the user could set (Discord: saber_er).
func TestBashAnalysisWaitsAsLongAsTheUserSays(t *testing.T) {
	for _, c := range []struct {
		network string
		want    time.Duration
	}{
		{`{}`, bashAnalysisTimeout},
		{`{"toolModelTimeout":0}`, bashAnalysisTimeout},
		{`{"toolModelTimeout":60000}`, time.Minute},
	} {
		tr, _, _ := newGateTestTurn(t)
		db := routetest.DB(t, `CREATE TABLE app_settings (id TEXT PRIMARY KEY, settings_data TEXT NOT NULL, created_at TEXT, updated_at TEXT);`)
		if _, err := db.Exec(`INSERT INTO app_settings VALUES ('default', ?, '', '')`, `{"toolModel":{"model":"p:m"},"network":`+c.network+`}`); err != nil {
			t.Fatal(err)
		}
		tr.r.DB = func() *sql.DB { return db }
		var left time.Duration
		tr.r.ToolText = func(ctx context.Context, providerID, modelID, instructions, prompt string) (string, bool, error) {
			if d, ok := ctx.Deadline(); ok {
				left = time.Until(d)
			}
			return `{"safeToAutoRun":false}`, true, nil
		}
		if _, err := tr.bashAnalyze(tr.ctx, "curl https://example.invalid", t.TempDir()); err != nil {
			t.Fatal(err)
		}
		if left > c.want || left < c.want-5*time.Second {
			t.Errorf("%s: the check had %s, want %s", c.network, left, c.want)
		}
	}
}
