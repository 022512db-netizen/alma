package activity

import (
	"context"
	"encoding/binary"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/routetest"
)

// G264: Go's pass embeds what runOnce would, in its order, and writes the
// blob Node's bufferToFloat32 reads back.
func TestEmbedPass(t *testing.T) {
	db := routetest.DB(t, schema)
	ctx := context.Background()
	for i := range 40 {
		emb := "NULL"
		if i == 3 {
			emb = "x'0000803f'"
		}
		if _, err := db.Exec(`INSERT INTO activity_ocr_frames (id, snapshot_id, session_id, text, created_at, embedding) VALUES (?, 'p', 's', ?, ?, `+emb+`)`,
			"f"+string(rune('A'+i)), "text "+string(rune('A'+i)), 1000-i); err != nil {
			t.Fatal(err)
		}
	}
	var asked []string
	var slept []time.Duration
	var logs []string
	embed := func(_ context.Context, text string) ([]float32, error) {
		asked = append(asked, text)
		switch text {
		case "text L":
			return nil, errors.New("tokenizer")
		case "text M":
			return nil, nil
		}
		return []float32{0.5, -1, float32(len(asked))}, nil
	}
	logf := func(f string, a ...any) { logs = append(logs, f) }
	n, err := EmbedPass(ctx, db, embed, func(d time.Duration) { slept = append(slept, d) }, logf)
	if err != nil || n != 30 || len(asked) != 32 || len(slept) != 8 || slept[0] != 250*time.Millisecond {
		t.Fatal(n, err, len(asked), slept)
	}
	// Oldest first (created_at ASC): the last inserted.
	if asked[0] != "text "+string(rune('A'+39)) {
		t.Fatal(asked[0])
	}
	var blob []byte
	var model string
	var dim int
	if err := db.QueryRow(`SELECT embedding, embedding_model, embedding_dim FROM activity_ocr_frames WHERE id = ?`, "f"+string(rune('A'+39))).Scan(&blob, &model, &dim); err != nil {
		t.Fatal(err)
	}
	if model != "multilingual-e5-small" || dim != 3 || len(blob) != 12 ||
		math.Float32frombits(binary.LittleEndian.Uint32(blob[4:])) != -1 || math.Float32frombits(binary.LittleEndian.Uint32(blob[8:])) != 1 {
		t.Fatal(model, dim, blob)
	}
	var left int
	_ = db.QueryRow(`SELECT COUNT(*) FROM activity_ocr_frames WHERE embedding IS NULL`).Scan(&left)
	if left != 9 || len(logs) != 2 || !strings.Contains(logs[0], "frame embedding failed") || !strings.Contains(logs[1], "embedded=") {
		t.Fatal(left, logs)
	}
	// A model that does not load: nothing written, ErrEmbedModel.
	bad := func(context.Context, string) ([]float32, error) { return nil, errors.New("no model") }
	if n, err := EmbedPass(ctx, db, bad, func(time.Duration) {}, logf); n != 0 || !errors.Is(err, ErrEmbedModel) {
		t.Fatal(n, err)
	}
	// Nothing pending: no model asked for.
	_, _ = db.Exec(`UPDATE activity_ocr_frames SET embedding = x'00' WHERE embedding IS NULL`)
	if n, err := EmbedPass(ctx, db, bad, nil, logf); n != 0 || err != nil {
		t.Fatal(n, err)
	}
}
