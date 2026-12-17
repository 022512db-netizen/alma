package acphost

import (
	"context"
	"database/sql"
	"strings"

	"github.com/yetone/alma/server-go/ai/acp"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/threadshttp"
)

const acpBackgroundNoticePrefix = "[Background update posted in this thread while idle — not typed by the user]"

type noticeRow struct {
	id       string
	uiID     string
	role     string
	text     string
	personal bool
	threadN  bool
	skip     bool
}

// trailingNoticesForACP reads any contiguous out-of-band notices (pn-* personal
// / herdr completion reports, cron notices, or thread notices sitting before a
// personal notice) inserted on the thread's active path immediately before the
// current trailing user turn.
//
// Why trailing threadNotices after the last personal notice are omitted here:
// noticesForModel turns them into user messages, and Go's ConvertMessagesToACP
// already includes consecutive trailing user messages on reused sessions.
// Personal notices stay role:"assistant", which breaks that trailing-user slice
// and caused reused ACP sessions to miss pn-* completion reports (Discord: lantian_x).
func trailingNoticesForACP(ctx context.Context, db *sql.DB, threadID string) []acp.PendingNotice {
	if db == nil || threadID == "" {
		return nil
	}
	rows := loadActiveTailRows(ctx, db, threadID)
	if len(rows) == 0 {
		return nil
	}

	// Skip the trailing consecutive user messages (the current user turn,
	// including any folded steers).
	i := len(rows) - 1
	for i >= 0 && rows[i].role == "user" {
		i--
	}
	if i < 0 {
		return nil
	}

	var rev []noticeRow
	for ; i >= 0; i-- {
		r := rows[i]
		if r.role != "assistant" || (!r.personal && !r.threadN) {
			break
		}
		if r.skip || r.text == "" {
			continue
		}
		rev = append(rev, r)
	}
	if len(rev) == 0 {
		return nil
	}

	// Reverse into chronological order.
	for l, r := 0, len(rev)-1; l < r; l, r = l+1, r-1 {
		rev[l], rev[r] = rev[r], rev[l]
	}

	// Trim trailing threadNotice items that sit strictly after the last personal
	// notice (or when there are no personal notices at all): ConvertMessagesToACP
	// already carries trailing consecutive user messages (including converted
	// threadNotice rows) on reused Go ACP sessions.
	end := len(rev)
	for end > 0 && !rev[end-1].personal {
		end--
	}
	rev = rev[:end]
	if len(rev) == 0 {
		return nil
	}

	out := make([]acp.PendingNotice, 0, len(rev))
	for _, r := range rev {
		prefix := acpBackgroundNoticePrefix
		if r.threadN && !r.personal {
			prefix = threadshttp.ThreadNoticePrefix
		}
		out = append(out, acp.PendingNotice{
			ID:   r.id,
			Text: prefix + "\n\n" + r.text,
		})
	}
	return out
}

func loadActiveTailRows(ctx context.Context, db *sql.DB, threadID string) []noticeRow {
	var metaRaw sql.NullString
	var activePath []string
	if err := db.QueryRowContext(ctx, `SELECT metadata FROM chat_threads WHERE id = ?`, threadID).Scan(&metaRaw); err == nil && metaRaw.Valid && metaRaw.String != "" {
		if v, err := jsonx.Parse([]byte(metaRaw.String)); err == nil {
			if o, ok := jsonx.AsObject(v); ok {
				if arr, ok := o.Val("activePath").([]any); ok {
					for _, x := range arr {
						if s, ok := x.(string); ok && s != "" {
							activePath = append(activePath, s)
						}
					}
				}
			}
		}
	}

	if len(activePath) > 0 {
		// Read from the tail backwards; stop as soon as we pass the trailing user
		// turn and reach the first non-notice message, avoiding scanning the whole thread.
		var rev []noticeRow
		seenNonUser := false
		for i := len(activePath) - 1; i >= 0; i-- {
			var msgRaw, rowMeta sql.NullString
			err := db.QueryRowContext(ctx, `SELECT message, metadata FROM chat_messages WHERE id = ?`, activePath[i]).Scan(&msgRaw, &rowMeta)
			if err != nil {
				continue
			}
			r := parseNoticeRow(threadID, activePath[i], msgRaw.String, rowMeta.String)
			rev = append(rev, r)
			if !seenNonUser {
				if r.role != "user" {
					seenNonUser = true
					if r.role != "assistant" || (!r.personal && !r.threadN) {
						break
					}
				}
				continue
			}
			if r.role != "assistant" || (!r.personal && !r.threadN) {
				break
			}
		}
		for l, r := 0, len(rev)-1; l < r; l, r = l+1, r-1 {
			rev[l], rev[r] = rev[r], rev[l]
		}
		return rev
	}

	// Fallback when activePath is absent: read the latest messages in order.
	rows, err := db.QueryContext(ctx, `SELECT id, message, metadata FROM chat_messages WHERE thread_id = ? ORDER BY created_at DESC, rowid DESC LIMIT 32`, threadID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var rev []noticeRow
	for rows.Next() {
		var id string
		var msgRaw, rowMeta sql.NullString
		if rows.Scan(&id, &msgRaw, &rowMeta) != nil {
			continue
		}
		rev = append(rev, parseNoticeRow(threadID, id, msgRaw.String, rowMeta.String))
	}
	for l, r := 0, len(rev)-1; l < r; l, r = l+1, r-1 {
		rev[l], rev[r] = rev[r], rev[l]
	}
	return rev
}

func parseNoticeRow(threadID, rowID, msgRaw, metaRaw string) noticeRow {
	r := noticeRow{id: rowID}
	var msgMeta *jsonx.Object
	if msgRaw != "" {
		if v, err := jsonx.Parse([]byte(msgRaw)); err == nil {
			if o, ok := jsonx.AsObject(v); ok {
				r.uiID, _ = o.Val("id").(string)
				r.role, _ = o.Val("role").(string)
				msgMeta, _ = jsonx.AsObject(o.Val("metadata"))
				if parts, ok := o.Val("parts").([]any); ok {
					var texts []string
					for _, p := range parts {
						if po, ok := jsonx.AsObject(p); ok && po.Val("type") == "text" {
							if s, ok := po.Val("text").(string); ok && strings.TrimSpace(s) != "" {
								texts = append(texts, s)
							}
						}
					}
					r.text = strings.Join(texts, "\n\n")
				}
			}
		}
	}
	var rowMeta *jsonx.Object
	if metaRaw != "" {
		if v, err := jsonx.Parse([]byte(metaRaw)); err == nil {
			rowMeta, _ = jsonx.AsObject(v)
		}
	}
	metaVal := func(k string) any {
		if rowMeta != nil && rowMeta.Has(k) {
			return rowMeta.Val(k)
		}
		if msgMeta != nil && msgMeta.Has(k) {
			return msgMeta.Val(k)
		}
		return nil
	}
	if metaVal("personal") != nil || strings.HasPrefix(r.uiID, "pn-") || strings.HasPrefix(rowID, threadID+"--pn-") {
		r.personal = true
	}
	if metaVal("threadNotice") == true {
		r.threadN = true
	}
	if jsonx.Truthy(metaVal("personalDuplicateOf")) {
		r.skip = true
	}
	if r.threadN && !r.personal && metaVal("noContext") == true {
		r.skip = true
	}
	return r
}
