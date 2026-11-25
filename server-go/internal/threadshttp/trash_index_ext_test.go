package threadshttp_test

import (
	"context"
	"database/sql"
	"time"

	"github.com/yetone/alma/server-go/internal/msgindex"
	"github.com/yetone/alma/server-go/internal/schema"
	"github.com/yetone/alma/server-go/internal/threadshttp"
)

// The trash tests (trash_routes_test.go) run on the real schema and index
// with the real msgindex, wired as server.go wires it.
func init() {
	threadshttp.TrashMigrateForTest = func(path string) error {
		_, err := schema.Migrate(context.Background(), path)
		return err
	}
	threadshttp.TrashIndexForTest = &threadshttp.TrashIndex{Text: msgindex.Text, Tokenize: msgindex.Tokenize,
		FTS: func(ctx context.Context, db *sql.DB, id, tid, text string) error {
			return msgindex.WriteFTS(ctx, db, id, tid, text)
		},
		Links: func(ctx context.Context, db *sql.DB, id, tid string, role any, text string, now time.Time) error {
			return msgindex.ReferenceLinks(ctx, db, id, tid, role, text, now)
		}}
}
