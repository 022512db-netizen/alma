package memories

import (
	"context"
	"strings"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// ScoredMemory is one hit of SearchAgent.
type ScoredMemory struct {
	ID      string
	Content string
	Score   float64
}

// SearchAgent searches one agent's semantic memories: botID's own, or the
// default Alma agent's for botID "" / "alma". The query is embedded as
// written (no rewrite: it is a lookup, not a turn), or looked for by its
// words when nothing can embed it. ok false when Go cannot search here.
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
	if !anyMemory(ctx, db) {
		return nil, true
	}
	results, err := s.searchText(ctx, db, query, searchOpts{limit: int64(limit), threshold: 0.1, botScoped: true, botID: botID})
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
