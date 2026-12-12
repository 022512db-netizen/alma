package startup

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// UpdateMessageContent is databaseService.updateMessageContent for the rows
// Go writes as Node does (an assistant message with no gallery image, its
// text tokenized as the FTS index does): ok=false leaves the write to Node,
// before anything was written (G279, an ACP tool part's stored state).
func UpdateMessageContent(ctx context.Context, db *sql.DB, id string, msg *jsonx.Object, now time.Time) (bool, error) {
	err := updateMessageContent(ctx, db, "", id, msg, now, Options{})
	if errors.Is(err, errLeave) {
		return false, nil
	}
	return true, err
}
