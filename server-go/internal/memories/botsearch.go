package memories

import (
	"context"
	"database/sql"
	"strings"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/store"
)

// ScoredMemory is one hit of SearchAgent.
type ScoredMemory struct {
	ID      string
	Content string
	Score   float64
}

// SearchAgent searches one agent's semantic memories: botID's own, or the
// default Alma agent's for botID "" / "alma". The query is embedded as
// written (no rewrite: it is a lookup, not a turn). ok false when Go
// cannot search here (no embedding provider, Node's embeddings, nothing
// stored): no hits.
func (s *Service) SearchAgent(ctx context.Context, botID, query string, limit int) (hits []ScoredMemory, ok bool) {
	query = strings.TrimSpace(query)
	if query == "" || s.Embed == nil {
		return nil, false
	}
	if botID == "alma" {
		botID = ""
	}
	if limit <= 0 {
		limit = 10
	}
	db, err := s.writeDB(ctx)
	if err != nil {
		return nil, false
	}
	var one int
	if db.QueryRowContext(ctx, `SELECT 1 FROM memory_embeddings LIMIT 1`).Scan(&one) != nil {
		return nil, true
	}
	emb, err := s.embed(ctx, query)
	if err != nil || emb.NoProvider || emb.Failed {
		return nil, false
	}
	vec, okv := queryVector(emb.JSON)
	if !okv || len(vec) != emb.Dims {
		return nil, false
	}
	opts := searchOpts{limit: int64(limit), threshold: 0.1, botScoped: true, botID: botID}
	var results []any
	err = writeTx(ctx, db, func(tx *sql.Tx) error {
		return store.WithScanCache(tx, func() (err error) {
			results, err = searchTx(db, tx, vec, opts)
			return err
		})
	})
	if err != nil {
		return nil, false
	}
	for _, r := range results {
		m, isObj := r.(*jsonx.Object)
		if !isObj {
			continue
		}
		id, _ := m.Val("id").(string)
		content, _ := m.Val("content").(string)
		score, _ := m.Val("score").(float64)
		hits = append(hits, ScoredMemory{ID: id, Content: content, Score: score})
	}
	return hits, true
}
