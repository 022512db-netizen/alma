package startup

// G468: "boot: startup steps left to Node (step left:
// cleanupStaleToolStates)" said nothing of which row check it was. Each
// leave now names itself, and the boot's why reads "step left:
// cleanupStaleToolStates: gallery images". A message with gallery images
// (an interrupted turn that had Read a screenshot, say) is written in Go
// by the row-image code turns already uses for G376.

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/msgindex"
)

// leaveWhy is errLeave with why.
type leaveWhy struct{ why string }

func (e *leaveWhy) Error() string { return errLeave.Error() + ": " + e.why }
func (e *leaveWhy) Unwrap() error { return errLeave }

func leave(why string) error { return &leaveWhy{why: why} }

// leaveWhyOf is the why a leave carries ("" when unsaid).
func leaveWhyOf(err error) string {
	var l *leaveWhy
	if errors.As(err, &l) {
		return l.why
	}
	return ""
}

// updateImageRow is updateMessageContent's write for a row with gallery
// images: the row and its gallery rows in one transaction (opts.Images),
// then the FTS row and the reference links.
func updateImageRow(ctx context.Context, db *sql.DB, threadID, id string, msg *jsonx.Object, now time.Time, opts Options) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	ok, err := opts.Images(ctx, tx, threadID, id, msg, jsISO(now))
	if err != nil {
		return err
	}
	if !ok {
		return leave("gallery images")
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return msgindex.Reindex(ctx, db, id, now)
}
