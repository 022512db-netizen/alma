package server

// Scheduled sends (electron/scheduledSend.ts, server.ts
// restoreScheduledSends): a message a thread sends by itself at a chosen
// time ("继续" once a usage limit resets). Node's timer sends it, and only a
// Node that ran restoreScheduledSends at boot has one, so a launch with a
// send still to go out needs Node at once, as an active loop does.
// Kill switch ALMA_NODE_GEN_LAZY_SCHEDULEDSEND=1.

import (
	"context"
	"database/sql"
	"math"
	"strings"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// scheduledSends counts the threads whose metadata.scheduledSend
// readScheduledSend takes: an object with non-blank text and a numeric at.
// sure=false: a row Go cannot read as drizzle's JSON column would.
func scheduledSends(ctx context.Context, db *sql.DB) (n int, sure bool) {
	rows, err := db.QueryContext(ctx, `SELECT metadata FROM chat_threads WHERE metadata IS NOT NULL AND instr(metadata, 'scheduledSend') > 0`)
	if err != nil {
		return 0, false
	}
	defer rows.Close()
	for rows.Next() {
		var raw sql.NullString
		if rows.Scan(&raw) != nil {
			return 0, false
		}
		v, err := jsonx.Parse([]byte(raw.String))
		if err != nil {
			return 0, false
		}
		meta, ok := jsonx.AsObject(v)
		if !ok {
			if strings.HasPrefix(strings.TrimSpace(raw.String), "{") {
				return 0, false
			}
			continue
		}
		s, ok := jsonx.AsObject(meta.Val("scheduledSend"))
		if !ok {
			continue
		}
		text, _ := s.Val("text").(string)
		if strings.TrimSpace(text) == "" {
			continue
		}
		if at, ok := s.Val("at").(float64); ok && !math.IsNaN(at) && !math.IsInf(at, 0) {
			n++
		}
	}
	return n, rows.Err() == nil
}

// scheduledSendBootNeed: a scheduled send waits on Node's timer.
func scheduledSendBootNeed(ctx context.Context, db *sql.DB) string {
	if !lazyIdleOn("SCHEDULEDSEND") {
		return ""
	}
	n, sure := scheduledSends(ctx, db)
	if !sure {
		return "scheduled sends unreadable"
	}
	if n > 0 {
		return "scheduled sends"
	}
	return ""
}
