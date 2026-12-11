package server

// G330: the model of a send whose frame names none (or an unprefixed one),
// resolved as Node's /ws/threads handler resolves it (threads/modelfill.go).

import (
	"context"
	"database/sql"
	"log"
	"strings"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// sendModelFill is the handler's `payload.data.model || thread?.model ||
// settings?.chat?.defaultModel`, then resolveUnprefixedModel for one with
// no colon. ok = false: a read failed or the value is not a string; Node
// resolves it.
func (s *Server) sendModelFill(ctx context.Context, threadID string, model any) (string, bool) {
	db := s.DB()
	if db == nil || s.Settings == nil {
		return "", false
	}
	if !jsonx.Truthy(model) {
		var m sql.NullString
		err := db.QueryRowContext(ctx, `SELECT model FROM chat_threads WHERE id = ?`, threadID).Scan(&m)
		switch {
		case err == sql.ErrNoRows:
			model = nil
		case err != nil:
			return "", false
		case m.Valid && m.String != "":
			model = m.String
		default:
			model = nil
		}
	}
	if !jsonx.Truthy(model) {
		st, err := s.Settings.Stored(ctx)
		if err != nil {
			return "", false
		}
		if st != nil {
			if chat, ok := st.Val("chat").(*jsonx.Object); ok {
				model = chat.Val("defaultModel")
			}
		}
	}
	m, ok := model.(string)
	if !ok || m == "" {
		return "", false
	}
	if !strings.Contains(m, ":") {
		r, err := resolveUnprefixedModel(ctx, db, m)
		if err != nil {
			return "", false
		}
		if r != "" {
			log.Printf("[WS] Resolved unprefixed model %q → %q", m, r)
			m = r
		}
	}
	return m, true
}
