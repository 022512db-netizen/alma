package activity

import (
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"math"
	"time"
)

// EmbedModel is ActivityEmbedder's DEFAULT_EMBEDDER_CONFIG.modelId: the
// multilingual model, so Chinese and Japanese OCR is covered.
const EmbedModel = "multilingual-e5-small"

// EmbedPassConfig is the rest of DEFAULT_EMBEDDER_CONFIG.
const (
	embedBatchSize = 4
	embedMaxPerRun = 32
	embedBatchGap  = 250 * time.Millisecond
)

// ErrEmbedModel is a pass that could not run its model (ensureModel threw):
// nothing was embedded.
var ErrEmbedModel = errors.New("activity: embedding model unavailable")

// EmbedPass is ActivityEmbedder.runOnce() with the model in Go (G264): the
// oldest frames still without an embedding, at most 32, are embedded four
// at a time with a pause between batches, each written as Node's
// updateOcrEmbedding writes it (a little-endian float32 blob, the model id
// and the dimension). A frame that fails is logged and skipped; embed
// answering an error for the first frame before anything was embedded is
// ErrEmbedModel (the model did not load). sleep nil is a real pause.
func EmbedPass(ctx context.Context, db *sql.DB, embed func(ctx context.Context, text string) ([]float32, error),
	sleep func(time.Duration), logf func(string, ...any)) (int, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, text FROM activity_ocr_frames WHERE embedding IS NULL ORDER BY created_at ASC LIMIT ?`, embedMaxPerRun)
	if err != nil {
		return 0, err
	}
	type pending struct{ id, text string }
	var todo []pending
	for rows.Next() {
		var id string
		var text sql.NullString
		if err := rows.Scan(&id, &text); err != nil {
			rows.Close()
			return 0, err
		}
		todo = append(todo, pending{id, text.String})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if len(todo) == 0 {
		return 0, nil
	}
	if sleep == nil {
		sleep = time.Sleep
	}
	embedded, tried := 0, 0
	for i := 0; i < len(todo); i += embedBatchSize {
		for _, f := range todo[i:min(i+embedBatchSize, len(todo))] {
			if err := ctx.Err(); err != nil {
				return embedded, err
			}
			vec, err := embed(ctx, f.text)
			tried++
			if err != nil {
				if embedded == 0 && tried == 1 {
					return 0, ErrEmbedModel
				}
				logf("[ActivityEmbedder] frame embedding failed: %s %v", f.id, err)
				continue
			}
			if len(vec) == 0 {
				continue
			}
			blob := make([]byte, 4*len(vec))
			for j, x := range vec {
				binary.LittleEndian.PutUint32(blob[4*j:], math.Float32bits(x))
			}
			if _, err := db.ExecContext(ctx, `UPDATE activity_ocr_frames SET embedding = ?, embedding_model = ?, embedding_dim = ? WHERE id = ?`,
				blob, EmbedModel, len(vec), f.id); err != nil {
				logf("[ActivityEmbedder] frame embedding failed: %s %v", f.id, err)
				continue
			}
			embedded++
		}
		// Yield between batches so the backfill never owns the CPU for long.
		sleep(embedBatchGap)
	}
	if embedded > 0 {
		logf("[ActivityEmbedder] embedded=%d frames (model=%s)", embedded, EmbedModel)
	}
	return embedded, nil
}
