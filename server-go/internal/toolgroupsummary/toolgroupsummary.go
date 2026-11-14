// Package toolgroupsummary is the Go port of POST /api/tool-group-summary
// (handleToolGroupSummary in electron/server.ts): a read of the
// tool_group_summaries cache. Summaries are written inside chat turns, by
// Node.
package toolgroupsummary

import (
	"database/sql"
	"errors"
	"net/http"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
)

// Group is the route group's kill-switch name.
const Group = "tool-group-summary"

// Register adds the route.
func Register(r *router.Registry, db func() *sql.DB) {
	r.Handle(http.MethodPost, "/api/tool-group-summary", Group, true, func(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
		in, ok := httpx.JSONBody(r, body, over)
		if !ok {
			return httpx.ErrDefer
		}
		_, ok1 := in.Val("messageId").(string)
		key, ok2 := in.Val("segmentKey").(string)
		_, ok3 := in.Val("toolCallIds").([]any)
		if !ok1 || !ok2 || !ok3 {
			httpx.Error(w, r, 400, "messageId, toolCallIds[], and segmentKey are required")
			return nil
		}
		if db == nil || db() == nil {
			return httpx.ErrDefer
		}
		summaries, err := read(db(), key)
		if err != nil {
			return httpx.ErrDefer // Node's 500 carries better-sqlite3's or JSON.parse's message
		}
		out := jsonx.NewObject()
		out.Set("segmentKey", key)
		out.Set("summaries", summaries)
		httpx.JSON(w, r, 200, out)
		return nil
	})
}

// read is getToolGroupSummary(key)?.summaries ?? null.
func read(db *sql.DB, key string) (any, error) {
	var v any
	err := db.QueryRow(`SELECT "summaries" FROM "tool_group_summaries" WHERE "segment_key" = ? LIMIT 1`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	switch x := v.(type) {
	case nil:
		return nil, nil
	case string:
		return jsonx.Parse([]byte(x))
	}
	return nil, httpx.ErrDefer
}
