package threadshttp

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"
	"unicode"

	"github.com/yetone/alma/server-go/internal/dbrow"
	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
)

const (
	// noticeBurstWindow coalesces identical back-to-back daemon notices within 60s.
	noticeBurstWindow = 60 * time.Second
	// noticeConsecutiveCap caps slower runaway loops (e.g. every 90s) after 3 identical tail notices.
	noticeConsecutiveCap    = 3
	noticeConsecutiveWindow = 15 * time.Minute
	// dedupeChunkSize stays comfortably below SQLite's default 999-parameter bind limit.
	dedupeChunkSize = 400
)

// noticeBurstNow is the wall clock for notice burst deduplication (tests may override).
var noticeBurstNow = time.Now

func registerDedupe(r *router.Registry, s *Service) {
	r.Handle(http.MethodPost, "/api/threads/:id/dedupe-replies", Group, true, s.dedupeReplies)
}

type dedupeRow struct {
	id         string
	parentID   sql.NullString
	msgRaw     string
	metaRaw    sql.NullString
	normText   string
	eligible   bool
	isBoundary bool
}

// trimJS trims whitespace matching JavaScript String.prototype.trim() (including U+FEFF).
func trimJS(s string) string {
	return strings.TrimFunc(s, func(r rune) bool {
		return unicode.IsSpace(r) || r == 0xFEFF
	})
}

// dedupeReplyClassify inspects one top-level chat_messages row and decides:
//   - eligible: true iff it is a pure-text / notification assistant reply that may be deduplicated
//   - normText: trimmed text key (non-empty whenever eligible is true)
//   - isBoundary: true for user/system/compaction/protected rows that separate assistant blocks
func dedupeReplyClassify(msgRaw, metaRaw string) (normText string, eligible bool, isBoundary bool) {
	var meta map[string]any
	if strings.TrimSpace(metaRaw) != "" {
		if err := json.Unmarshal([]byte(metaRaw), &meta); err != nil {
			return "", false, true
		}
	}
	if meta != nil {
		if truthyAny(meta["isCompactionIndicator"]) ||
			truthyAny(meta["isCompactionSummary"]) ||
			truthyAny(meta["isRecoveryInjected"]) {
			return "", false, true
		}
		if s, ok := meta["compactionSummary"].(string); ok && trimJS(s) != "" {
			return "", false, true
		}
		if n, ok := meta["compactedPartsBefore"].(float64); ok && n > 0 {
			return "", false, true
		}
	}

	var msg map[string]any
	if err := json.Unmarshal([]byte(msgRaw), &msg); err != nil {
		return "", false, true
	}
	role, _ := msg["role"].(string)
	if role != "assistant" {
		return "", false, true
	}

	// Never deduplicate assistant messages carrying voice clips or attached end-resource cards.
	if meta != nil {
		if truthyAny(meta["voice"]) {
			return "", false, false
		}
		if res, ok := meta["endResources"].([]any); ok && len(res) > 0 {
			return "", false, false
		}
	}

	var textChunks []string
	if rawParts, hasParts := msg["parts"]; hasParts && rawParts != nil {
		parts, ok := rawParts.([]any)
		if !ok {
			return "", false, false
		}
		for _, p := range parts {
			po, ok := p.(map[string]any)
			if !ok {
				return "", false, false
			}
			pt, _ := po["type"].(string)
			switch pt {
			case "text":
				if t, ok := po["text"].(string); ok && trimJS(t) != "" {
					textChunks = append(textChunks, t)
				}
			case "step-start", "reasoning":
				// Structural step delimiters and reasoning blocks do not introduce
				// distinct tool/file/image outputs.
			default:
				// Tool calls/outputs, files, images, sources, widgets, or unknown rich parts.
				return "", false, false
			}
		}
	} else if c, ok := msg["content"].(string); ok {
		if trimJS(c) != "" {
			textChunks = append(textChunks, c)
		}
	}

	norm := trimJS(strings.Join(textChunks, "\n"))
	if norm == "" {
		return "", false, false
	}
	return norm, true, false
}

func truthyAny(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case float64:
		return x != 0
	case string:
		return x != ""
	default:
		return true
	}
}

// planDedupe selects duplicate assistant message IDs to delete from activePath.
// When targetMessageID != "", it removes all other matching eligible assistant copies in the
// same assistant block (bounded by user/compaction messages), keeping the earliest copy.
// When targetMessageID == "", it collapses every consecutive run of identical eligible
// assistant messages across the entire active path, keeping the first of each run.
func planDedupe(activePath []string, byID map[string]*dedupeRow, targetMessageID string) (toDelete []string, surviving []string) {
	delSet := make(map[string]bool)
	if targetMessageID != "" {
		targetIdx := -1
		for i, id := range activePath {
			if id == targetMessageID {
				targetIdx = i
				break
			}
		}
		if targetIdx >= 0 {
			target := byID[activePath[targetIdx]]
			if target != nil && target.eligible {
				segStart := targetIdx
				for segStart > 0 && !byID[activePath[segStart-1]].isBoundary {
					segStart--
				}
				segEnd := targetIdx + 1
				for segEnd < len(activePath) && !byID[activePath[segEnd]].isBoundary {
					segEnd++
				}
				keptFirst := false
				for i := segStart; i < segEnd; i++ {
					row := byID[activePath[i]]
					if row == nil || !row.eligible || row.normText != target.normText {
						continue
					}
					if !keptFirst {
						keptFirst = true
					} else {
						delSet[row.id] = true
					}
				}
			}
		}
	} else {
		prevText := ""
		for _, id := range activePath {
			row := byID[id]
			if row == nil || !row.eligible {
				prevText = ""
				continue
			}
			if prevText != "" && row.normText == prevText {
				delSet[id] = true
			} else {
				prevText = row.normText
			}
		}
	}

	surviving = make([]string, 0, len(activePath)-len(delSet))
	toDelete = make([]string, 0, len(delSet))
	for _, id := range activePath {
		if delSet[id] {
			toDelete = append(toDelete, id)
		} else {
			surviving = append(surviving, id)
		}
	}
	return toDelete, surviving
}

func (s *Service) dedupeReplies(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	db, err := s.writeDB()
	if err != nil {
		return err
	}
	threadID := router.Param(r, "id")
	var in *jsonx.Object
	if len(bytes.TrimSpace(body)) == 0 && !over {
		in = jsonx.NewObject()
	} else {
		var ok bool
		in, ok = jsonBody(r, body, over)
		if !ok {
			return httpx.ErrDefer
		}
	}
	var messageID string
	if v, has := in.Get("messageId"); has && v != nil {
		str, ok := v.(string)
		if !ok {
			httpx.Error(w, r, http.StatusBadRequest, "messageId must be a string")
			return nil
		}
		messageID = strings.TrimSpace(str)
	}

	if s.Busy != nil && s.Busy(threadID) {
		httpx.Error(w, r, http.StatusConflict, "Thread is generating")
		return nil
	}
	if s.BeginWrite != nil {
		end, ok := s.BeginWrite(threadID)
		if !ok {
			httpx.Error(w, r, http.StatusConflict, "Thread is generating")
			return nil
		}
		defer end()
	}

	var (
		status        int
		errMsg        string
		removed       int
		kept          int
		updatedThread *jsonx.Object
	)
	if err := writeTx(r.Context(), db, func(tx *sql.Tx) error {
		var (
			metaRaw sql.NullString
			gen     sql.NullInt64
		)
		err := tx.QueryRowContext(r.Context(), `SELECT "metadata", "is_generating" FROM "chat_threads" WHERE "id" = ?`, threadID).Scan(&metaRaw, &gen)
		if errors.Is(err, sql.ErrNoRows) {
			status, errMsg = http.StatusNotFound, "Thread not found"
			return nil
		}
		if err != nil {
			return err
		}
		if gen.Valid && gen.Int64 != 0 {
			status, errMsg = http.StatusConflict, "Thread is generating"
			return nil
		}

		// Load all top-level messages on this thread.
		rows, err := tx.QueryContext(r.Context(),
			`SELECT "id", "parent_id", "message", "metadata" FROM "chat_messages" WHERE "thread_id" = ? AND "parent_tool_call_id" IS NULL ORDER BY "timestamp" ASC, "created_at" ASC, rowid ASC`,
			threadID)
		if err != nil {
			return err
		}
		var orderedAll []string
		byID := make(map[string]*dedupeRow)
		for rows.Next() {
			var dr dedupeRow
			if err := rows.Scan(&dr.id, &dr.parentID, &dr.msgRaw, &dr.metaRaw); err != nil {
				rows.Close()
				return err
			}
			dr.normText, dr.eligible, dr.isBoundary = dedupeReplyClassify(dr.msgRaw, dr.metaRaw.String)
			orderedAll = append(orderedAll, dr.id)
			byID[dr.id] = &dr
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}

		if messageID != "" {
			if _, ok := byID[messageID]; !ok {
				status, errMsg = http.StatusNotFound, "Message not found"
				return nil
			}
		}

		// Parse thread metadata preserving key order where possible.
		var threadMeta *jsonx.Object
		if strings.TrimSpace(metaRaw.String) != "" {
			if parsed, perr := jsonx.Parse([]byte(metaRaw.String)); perr == nil {
				if obj, ok := jsonx.AsObject(parsed); ok {
					threadMeta = obj
				}
			}
		}
		if threadMeta == nil {
			threadMeta = jsonx.NewObject()
		}

		// Resolve activePath: prefer stored metadata.activePath filtered to existing top-level rows,
		// falling back to timestamp-ordered top-level rows when absent/empty.
		var activePath []string
		if rawPath, ok := threadMeta.Val("activePath").([]any); ok && len(rawPath) > 0 {
			seen := make(map[string]bool, len(rawPath))
			for _, item := range rawPath {
				if id, ok := item.(string); ok && !seen[id] {
					if _, exists := byID[id]; exists {
						seen[id] = true
						activePath = append(activePath, id)
					}
				}
			}
		}
		if len(activePath) == 0 {
			activePath = orderedAll
		}

		toDelete, surviving := planDedupe(activePath, byID, messageID)
		removed = len(toDelete)
		kept = len(surviving)
		if removed == 0 {
			return nil
		}

		delSet := make(map[string]bool, removed)
		for _, id := range toDelete {
			delSet[id] = true
		}

		// Build redirect map: every deleted message maps to its nearest surviving ancestor on activePath.
		redirect := make(map[string]string, removed)
		lastKept := ""
		for _, id := range activePath {
			if delSet[id] {
				redirect[id] = lastKept
			} else {
				lastKept = id
			}
		}

		// Re-link every surviving message in the thread (both on-path and off-path branches/subagents)
		// whose parent_id points to a deleted row so the conversation tree never breaks.
		relinkRows, err := tx.QueryContext(r.Context(),
			`SELECT "id", "parent_id" FROM "chat_messages" WHERE "thread_id" = ? AND "parent_id" IS NOT NULL`,
			threadID)
		if err != nil {
			return err
		}
		type relink struct {
			id        string
			newParent string
		}
		var relinks []relink
		for relinkRows.Next() {
			var cid, pid string
			if err := relinkRows.Scan(&cid, &pid); err != nil {
				relinkRows.Close()
				return err
			}
			if delSet[cid] {
				continue
			}
			if newP, broken := redirect[pid]; broken {
				relinks = append(relinks, relink{id: cid, newParent: newP})
			}
		}
		relinkRows.Close()
		if err := relinkRows.Err(); err != nil {
			return err
		}
		for _, rl := range relinks {
			var p any
			if rl.newParent != "" {
				p = rl.newParent
			}
			if _, err := tx.ExecContext(r.Context(), `UPDATE "chat_messages" SET "parent_id" = ? WHERE "id" = ?`, p, rl.id); err != nil {
				return err
			}
		}

		// Clean up derived caches, FTS, references, and chat_messages rows in chunks.
		if err := deleteMessagesBatch(r.Context(), tx, toDelete); err != nil {
			return err
		}

		// Update metadata.activePath and clean any deleted ids out of metadata.savedTails.
		survAny := make([]any, len(surviving))
		for i, id := range surviving {
			survAny[i] = id
		}
		threadMeta.Set("activePath", survAny)
		if st, ok := jsonx.AsObject(threadMeta.Val("savedTails")); ok {
			nextTails := jsonx.NewObject()
			for _, k := range st.Keys() {
				if delSet[k] {
					continue
				}
				if arr, ok := st.Val(k).([]any); ok {
					filtered := make([]any, 0, len(arr))
					for _, v := range arr {
						if s, ok := v.(string); ok && !delSet[s] {
							filtered = append(filtered, s)
						}
					}
					nextTails.Set(k, filtered)
				}
			}
			threadMeta.Set("savedTails", nextTails)
		}

		if _, err := tx.ExecContext(r.Context(),
			`UPDATE "chat_threads" SET "metadata" = ?, "updated_at" = ? WHERE "id" = ?`,
			jsonx.MarshalString(threadMeta), dbrow.Now(), threadID); err != nil {
			return err
		}

		updatedThread, err = threadsTable.One(tx, `WHERE "id" = ?`, threadID)
		return err
	}); err != nil {
		return err
	}

	if status != 0 {
		httpx.Error(w, r, status, errMsg)
		return nil
	}

	if removed > 0 {
		if updatedThread != nil {
			s.broadcast(r.Context(), "thread_updated", updatedThread)
		}
		reloaded := jsonx.NewObject()
		reloaded.Set("threadId", threadID)
		reloaded.Set("removed", removed)
		reloaded.Set("kept", kept)
		reloaded.Set("reason", "dedupe_replies")
		s.broadcast(r.Context(), "thread_messages_reloaded", reloaded)
		log.Printf("[threads-http] dedupe-replies thread %s: removed=%d kept=%d", threadID, removed, kept)
	}

	data := jsonx.NewObject()
	data.Set("removed", removed)
	data.Set("kept", kept)
	out := jsonx.NewObject()
	out.Set("success", true)
	out.Set("data", data)
	httpx.JSON(w, r, http.StatusOK, out)
	return nil
}

// deleteMessagesBatch deletes messages and their gallery/reference/FTS entries in SQLite-safe chunks.
func deleteMessagesBatch(ctx context.Context, tx *sql.Tx, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	deleteMessagesFTSBatch(ctx, tx, ids)
	for start := 0; start < len(ids); start += dedupeChunkSize {
		end := start + dedupeChunkSize
		if end > len(ids) {
			end = len(ids)
		}
		chunk := ids[start:end]
		args := make([]any, len(chunk))
		for i, id := range chunk {
			args[i] = id
		}
		in := `(` + strings.TrimSuffix(strings.Repeat("?,", len(chunk)), ",") + `)`
		_, _ = tx.ExecContext(ctx, `DELETE FROM gallery_images WHERE message_id IN `+in, args...)
		_, _ = tx.ExecContext(ctx, `DELETE FROM reference_links WHERE message_id IN `+in, args...)
		if _, err := tx.ExecContext(ctx, `DELETE FROM "chat_messages" WHERE "id" IN `+in, args...); err != nil {
			return err
		}
	}
	return nil
}

// deleteMessagesFTSBatch removes FTS rows for ids in bulk, using messages_fts_map when ready.
func deleteMessagesFTSBatch(ctx context.Context, tx *sql.Tx, ids []string) {
	var ftsMapReady string
	mapReady := tx.QueryRowContext(ctx, `SELECT value FROM fts_metadata WHERE key = 'fts_map_v1'`).Scan(&ftsMapReady) == nil && ftsMapReady == "1"
	contentless := false
	if mapReady {
		var clFlag string
		contentless = tx.QueryRowContext(ctx, `SELECT value FROM fts_metadata WHERE key = 'messages_fts_contentless'`).Scan(&clFlag) == nil && clFlag == "1"
	}
	for start := 0; start < len(ids); start += dedupeChunkSize {
		end := start + dedupeChunkSize
		if end > len(ids) {
			end = len(ids)
		}
		chunk := ids[start:end]
		if mapReady {
			args := make([]any, len(chunk))
			for i, id := range chunk {
				args[i] = id
			}
			in := `(` + strings.TrimSuffix(strings.Repeat("?,", len(chunk)), ",") + `)`
			rows, err := tx.QueryContext(ctx, `SELECT message_id, fts_rowid FROM messages_fts_map WHERE message_id IN `+in, args...)
			if err == nil {
				type pair struct {
					id    string
					rowid int64
				}
				var pairs []pair
				for rows.Next() {
					var p pair
					if rows.Scan(&p.id, &p.rowid) == nil {
						pairs = append(pairs, p)
					}
				}
				rows.Close()
				for _, p := range pairs {
					if contentless {
						_, _ = tx.ExecContext(ctx, `DELETE FROM messages_fts WHERE rowid = ?`, p.rowid)
					} else {
						_, _ = tx.ExecContext(ctx, `DELETE FROM messages_fts WHERE rowid = ? AND message_id = ?`, p.rowid, p.id)
					}
				}
				if len(pairs) > 0 {
					_, _ = tx.ExecContext(ctx, `DELETE FROM messages_fts_map WHERE message_id IN `+in, args...)
				}
				continue
			}
			if contentless {
				continue
			}
		}
		args := make([]any, len(chunk))
		for i, id := range chunk {
			args[i] = id
		}
		in := `(` + strings.TrimSuffix(strings.Repeat("?,", len(chunk)), ",") + `)`
		_, _ = tx.ExecContext(ctx, `DELETE FROM messages_fts WHERE message_id IN `+in, args...)
	}
}

// parseNoticeTime parses ISO timestamps stored in chat_messages.created_at / timestamp.
func parseNoticeTime(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t, true
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, true
	}
	return time.Time{}, false
}

// noticeBurstDuplicate checks whether posting trimmedText to threadID would repeat an
// identical recent assistant/notice message at the tail of the thread's active path.
// It returns generating=true if chat_threads.is_generating is set so callers defer/409
// identically to normal notice posting.
func noticeBurstDuplicate(ctx context.Context, db *sql.DB, threadID, trimmedText string) (existingID string, generating bool, matched bool) {
	trimmedText = trimJS(trimmedText)
	if trimmedText == "" {
		return "", false, false
	}
	var (
		metaRaw sql.NullString
		gen     sql.NullInt64
	)
	if err := db.QueryRowContext(ctx, `SELECT "metadata", "is_generating" FROM "chat_threads" WHERE "id" = ?`, threadID).Scan(&metaRaw, &gen); err != nil {
		return "", false, false
	}
	if gen.Valid && gen.Int64 != 0 {
		return "", true, false
	}

	var tailIDs []string
	if strings.TrimSpace(metaRaw.String) != "" {
		var m struct {
			ActivePath []string `json:"activePath"`
		}
		if json.Unmarshal([]byte(metaRaw.String), &m) == nil && len(m.ActivePath) > 0 {
			start := len(m.ActivePath) - noticeConsecutiveCap
			if start < 0 {
				start = 0
			}
			tailIDs = m.ActivePath[start:]
		}
	}

	type tailMsg struct {
		id        string
		msgRaw    string
		metaRaw   sql.NullString
		createdAt string
		timestamp string
	}
	var tail []tailMsg
	if len(tailIDs) > 0 {
		args := make([]any, len(tailIDs))
		for i, id := range tailIDs {
			args[i] = id
		}
		in := `(` + strings.TrimSuffix(strings.Repeat("?,", len(tailIDs)), ",") + `)`
		rows, err := db.QueryContext(ctx,
			`SELECT "id", "message", "metadata", "created_at", "timestamp" FROM "chat_messages" WHERE "thread_id" = ? AND "id" IN `+in,
			append([]any{threadID}, args...)...)
		if err != nil {
			return "", false, false
		}
		byID := make(map[string]tailMsg, len(tailIDs))
		for rows.Next() {
			var tm tailMsg
			if rows.Scan(&tm.id, &tm.msgRaw, &tm.metaRaw, &tm.createdAt, &tm.timestamp) == nil {
				byID[tm.id] = tm
			}
		}
		rows.Close()
		for _, id := range tailIDs {
			if tm, ok := byID[id]; ok {
				tail = append(tail, tm)
			}
		}
	} else {
		rows, err := db.QueryContext(ctx,
			`SELECT "id", "message", "metadata", "created_at", "timestamp" FROM "chat_messages" WHERE "thread_id" = ? AND "parent_tool_call_id" IS NULL ORDER BY "timestamp" DESC, "created_at" DESC, rowid DESC LIMIT ?`,
			threadID, noticeConsecutiveCap)
		if err != nil {
			return "", false, false
		}
		for rows.Next() {
			var tm tailMsg
			if rows.Scan(&tm.id, &tm.msgRaw, &tm.metaRaw, &tm.createdAt, &tm.timestamp) == nil {
				tail = append(tail, tm)
			}
		}
		rows.Close()
		// Reverse to chronological order (oldest -> newest).
		for i, j := 0, len(tail)-1; i < j; i, j = i+1, j-1 {
			tail[i], tail[j] = tail[j], tail[i]
		}
	}
	if len(tail) == 0 {
		return "", false, false
	}

	now := noticeBurstNow()
	last := tail[len(tail)-1]
	norm, eligible, _ := dedupeReplyClassify(last.msgRaw, last.metaRaw.String)
	if !eligible || norm != trimmedText {
		return "", false, false
	}
	lastTime, ok := parseNoticeTime(last.createdAt)
	if !ok {
		lastTime, ok = parseNoticeTime(last.timestamp)
	}
	if !ok {
		return "", false, false
	}
	// Rule 1: identical notice appended as the latest message within 60s -> coalesce immediately.
	if age := now.Sub(lastTime); age <= noticeBurstWindow {
		return last.id, false, true
	}
	// Rule 2: 3+ consecutive identical tail notices within 15m -> suppress runaway loop repeats.
	if len(tail) >= noticeConsecutiveCap && now.Sub(lastTime) <= noticeConsecutiveWindow {
		allMatch := true
		for i := len(tail) - noticeConsecutiveCap; i < len(tail); i++ {
			n, el, _ := dedupeReplyClassify(tail[i].msgRaw, tail[i].metaRaw.String)
			if !el || n != trimmedText {
				allMatch = false
				break
			}
		}
		if allMatch {
			return last.id, false, true
		}
	}
	return "", false, false
}
