package threadshttp

// G376: getThread's extractAndPersistImages rewrite of an image file part
// whose gallery row has a file on disk but whose url is not this server's
// gallery cache URL (the server came up on another port, or a data: URL
// was cached already): the url becomes this server's, and the row is
// persisted (updateMessageContent: the message and updatedAt, the gallery
// rows, then the FTS row), in Go. The response keeps the row's old
// updatedAt, as Node's does. Kill switch ALMA_NODE_GALLERY_URL_FIX=1: such a
// thread is read by Node again.

import (
	"context"
	"database/sql"
	"log"
	"os"

	"github.com/yetone/alma/server-go/internal/dbrow"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/turns"
)

// staleGalleryWhy is imageRowWhy's phrase for that row.
const staleGalleryWhy = "stale gallery URL"

// staleGallery: the read met such a row; getThread reads again in a write
// transaction with galleryFixImages.
type staleGallery struct{ deferReason }

func (e *staleGallery) Unwrap() error { return errDefer }

func (s *Service) galleryFixOn() bool {
	return s.threadImages() != nil && s.DataDir != "" && os.Getenv("ALMA_NODE_GALLERY_URL_FIX") != "1"
}

// galleryFixImages is threadImages for a read in the write transaction tx:
// the rows it rewrites are written in tx and their ids appended to fixed.
func (s *Service) galleryFixImages(ctx context.Context, tx *sql.Tx, fixed *[]string) func(dbtx, *jsonx.Object) string {
	if !s.galleryFixOn() {
		return s.threadImages()
	}
	return func(q dbtx, row *jsonx.Object) string {
		return s.imageRowPass(q, row, func(id string, msg *jsonx.Object) error {
			threadID, _ := row.Val("threadId").(string)
			ok, err := turns.RewriteImageRow(ctx, tx, s.DataDir, s.PublicPort, threadID, id, msg, dbrow.Now())
			if err == nil && !ok {
				err = errDefer
			}
			if err == nil {
				*fixed = append(*fixed, id)
			}
			return err
		})
	}
}

// reindexFixed is updateMessageContent's FTS update for the rows a
// committed getThread rewrote.
func (s *Service) reindexFixed(ctx context.Context, db *sql.DB, fixed []string) {
	if s.Reindex == nil {
		return
	}
	for _, id := range fixed {
		if handled, err := s.Reindex(ctx, db, id); !handled || err != nil {
			log.Printf("[getThread] row %s: FTS update: handled=%v %v", id, handled, err)
		}
	}
}
