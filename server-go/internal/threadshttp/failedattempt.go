package threadshttp

// G25: the cleanup of a failed attempt of a Node-less Go turn, as Node's
// finalizeTurnError makes it before its retry shell decides:
//
//   - FixStuckToolStates is fixMessageStuckToolStates: the attempt's tool
//     parts still streaming or waiting for input end as output-error with
//     the attempt's error text, a streaming reasoning part ends done, the
//     row is rewritten (updateMessageContent: the message, the gallery
//     sync, FTS) and stamped {_stuckStateFixed} (updateMessageMetadata),
//     and the enriched row comes back for message_updated;
//   - DiscardFailedAssistant is databaseService.discardFailedAssistantMessage
//     for an empty stream: the attempt's assistant row, only while it is the
//     thread's active tail, leaves the path (and savedTails) and the table in
//     one transaction, then its gallery rows, FTS row and reference links;
//   - RollbackFailedReplacement (G26) is rollbackFailedReplacement, the
//     empty stream of a retry: the replacement row leaves the path for the
//     row it replaced (and that row's saved tail) and leaves the table, in
//     one transaction, then its gallery rows, FTS row and reference links.
//
// The caller broadcasts what comes back on the turn's socket.

import (
	"context"
	"database/sql"
	"log"
	"strings"
	"time"

	"github.com/yetone/alma/server-go/internal/dbrow"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// StuckTaskInfo is the subagent task spawned by a stuck Task tool call.
type StuckTaskInfo struct {
	ID      string
	Status  string
	Running bool
}

// FormatStuckTaskErrorText enriches a stuck Task tool part's errorText with
// the spawned subagent's taskId and TaskOutput instructions (subagentControl.ts
// formatStuckTaskErrorText).
func FormatStuckTaskErrorText(baseErrorText string, info StuckTaskInfo) string {
	if info.Running {
		return baseErrorText + `. Subagent is still running in the background (taskId: "` + info.ID + `"). Call TaskOutput(task_id: "` + info.ID + `", block: true) to wait for its result; the conversation will also resume automatically when it finishes.`
	}
	if info.Status == "completed" || info.Status == "failed" {
		return baseErrorText + `. Subagent (taskId: "` + info.ID + `") has already ` + info.Status + `; call TaskOutput(task_id: "` + info.ID + `", block: false) to read its result.`
	}
	return baseErrorText + `. Subagent (taskId: "` + info.ID + `") was interrupted; call TaskOutput(task_id: "` + info.ID + `", block: false) to inspect it or Task(resume: "` + info.ID + `") to continue it.`
}

// fixStuckParts is the parts map of fixMessageStuckToolStates: the message
// with its stuck parts settled, nil when none was stuck.
func fixStuckParts(msg *jsonx.Object, errorText string, lookup func(toolCallID string) (StuckTaskInfo, bool)) *jsonx.Object {
	parts, ok := msg.Val("parts").([]any)
	if !ok || len(parts) == 0 {
		return nil
	}
	updated := false
	out := make([]any, len(parts))
	for i, pv := range parts {
		out[i] = pv
		part, ok := jsonx.AsObject(pv)
		if !ok {
			continue
		}
		typ, _ := part.Val("type").(string)
		state, _ := part.Val("state").(string)
		if (strings.HasPrefix(typ, "tool-") || typ == "dynamic-tool") && (state == "input-streaming" || state == "input-available") {
			callID := jsonx.ToString(part.Val("toolCallId"))
			log.Printf("[fixMessageStuckToolStates] Fixing stuck tool %s from %s to output-error", callID, state)
			partErr := errorText
			toolName, _ := part.Val("toolName").(string)
			if (typ == "tool-Task" || (typ == "dynamic-tool" && toolName == "Task")) && callID != "" && lookup != nil {
				if info, found := lookup(callID); found && info.ID != "" {
					partErr = FormatStuckTaskErrorText(errorText, info)
				}
			}
			p := part.Clone()
			p.Set("state", "output-error")
			p.Set("errorText", partErr)
			out[i] = p
			updated = true
			continue
		}
		if typ == "reasoning" && state == "streaming" {
			log.Printf("[fixMessageStuckToolStates] Fixing stuck reasoning from streaming to done")
			p := part.Clone()
			p.Set("state", "done")
			out[i] = p
			updated = true
		}
	}
	if !updated {
		return nil
	}
	m := msg.Clone()
	m.Set("parts", out)
	return m
}

// FixStuckToolStates settles the stuck parts of the assistant row rowID
// with errorText; the enriched row to broadcast as message_updated, nil
// when nothing was stuck (or the row is one Go leaves: a missing row, an
// image the broadcast would rewrite, a non-assistant row).
func (s *Service) FixStuckToolStates(ctx context.Context, rowID, errorText string) *jsonx.Object {
	db, err := s.db()
	if err != nil {
		return nil
	}
	var lookup func(toolCallID string) (StuckTaskInfo, bool)
	if s.TaskByToolCall != nil {
		lookup = func(toolCallID string) (StuckTaskInfo, bool) {
			return s.TaskByToolCall(rowID, toolCallID)
		}
	}
	var out *jsonx.Object
	fixed := false
	err = writeTx(ctx, db, func(tx *sql.Tx) error {
		if bad, err := surrogateCols(tx, []string{rowID}); err != nil || bad {
			return errDefer
		}
		row, err := messagesTable.One(tx, `WHERE "id" = ?`, rowID)
		if err != nil || row == nil {
			return errDefer
		}
		msg, ok := jsonx.AsObject(row.Val("message"))
		if !ok || msg.Val("role") != "assistant" {
			return errDefer
		}
		next := fixStuckParts(msg, errorText, lookup)
		if next == nil {
			return nil
		}
		if img, err := imageLike(next); err != nil || img {
			log.Printf("[fixMessageStuckToolStates] G25 gap: row %s carries images, left as it is", rowID)
			return errDefer
		}
		if _, err := tx.ExecContext(ctx, `UPDATE chat_messages SET message = ?, updated_at = ? WHERE id = ?`,
			jsonx.MarshalString(next), dbrow.Now(), rowID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM gallery_images WHERE message_id = ?`, rowID); err != nil {
			return err
		}
		patch := jsonx.NewObject()
		patch.Set("_stuckStateFixed", float64(time.Now().UnixMilli()))
		if err := mergeMessageMetadata(ctx, tx, rowID, patch); err != nil {
			return err
		}
		fixed = true
		out, _, err = rereadForBroadcast(tx, rowID)
		return err
	})
	if err != nil || !fixed {
		return nil
	}
	if s.Reindex != nil {
		if handled, err := s.Reindex(ctx, db, rowID); !handled || err != nil {
			log.Printf("[fixMessageStuckToolStates] row %s: FTS update: handled=%v %v", rowID, handled, err)
		}
	}
	return out
}

// DiscardFailedAssistant removes threadID's assistant row rowID when it is
// the active tail; the thread row to broadcast as thread_updated after
// message_deleted, nil when nothing was removed.
func (s *Service) DiscardFailedAssistant(ctx context.Context, threadID, rowID string) *jsonx.Object {
	db, err := s.db()
	if err != nil {
		return nil
	}
	var thread *jsonx.Object
	err = writeTx(ctx, db, func(tx *sql.Tx) error {
		m, err := messagesTable.One(tx, `WHERE "id" = ?`, rowID)
		if err != nil || m == nil || m.Val("threadId") != threadID {
			return errDefer
		}
		if msg, ok := jsonx.AsObject(m.Val("message")); !ok || msg.Val("role") != "assistant" {
			return errDefer
		}
		t, err := threadsTable.One(tx, `WHERE "id" = ?`, threadID)
		if err != nil || t == nil {
			return errDefer
		}
		meta, ok := spreadBase(t.Val("metadata"))
		if !ok {
			return errDefer
		}
		path := []any{}
		if p, ok := meta.Val("activePath").([]any); ok {
			path = append(path, p...)
		}
		if len(path) == 0 || path[len(path)-1] != rowID {
			return errDefer
		}
		tails, ok := spreadBase(meta.Val("savedTails"))
		if !ok {
			return errDefer
		}
		tails.Delete(rowID)
		meta.Set("activePath", path[:len(path)-1])
		meta.Set("savedTails", tails)
		u := jsonx.NewObject()
		u.Set("metadata", meta)
		if row, err := updateRow(tx, threadID, u, false); err != nil || row == nil {
			return errDefer
		}
		res, err := tx.ExecContext(ctx, `DELETE FROM "chat_messages" WHERE "id" = ?`, rowID)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return errDefer
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM gallery_images WHERE message_id = ?`, rowID); err != nil {
			return err
		}
		deleteMessageFTS(ctx, tx, rowID)
		tx.ExecContext(ctx, `DELETE FROM reference_links WHERE message_id = ?`, rowID) //nolint:errcheck
		thread, err = threadsTable.One(tx, `WHERE "id" = ?`, threadID)
		return err
	})
	if err != nil {
		return nil
	}
	return thread
}

// RollbackFailedReplacement undoes threadID's replacement row replacementID
// of targetID (a retry's empty attempt): targetID and its saved tail take
// the replacement's place on the active path, and the replacement row goes.
// The thread row to broadcast as thread_updated after message_deleted, nil
// when nothing was rolled back (Node's false: the rows are not the same
// slot's, the replacement is not on the path, or the target already is).
func (s *Service) RollbackFailedReplacement(ctx context.Context, threadID, targetID, replacementID string) *jsonx.Object {
	db, err := s.db()
	if err != nil {
		return nil
	}
	var thread *jsonx.Object
	err = writeTx(ctx, db, func(tx *sql.Tx) error {
		target, err := messagesTable.One(tx, `WHERE "id" = ?`, targetID)
		if err != nil || target == nil || target.Val("threadId") != threadID {
			return errDefer
		}
		repl, err := messagesTable.One(tx, `WHERE "id" = ?`, replacementID)
		if err != nil || repl == nil || repl.Val("threadId") != threadID {
			return errDefer
		}
		// (slotId ?? id) of each.
		slot := func(row *jsonx.Object, id string) any {
			if v := row.Val("slotId"); v != nil {
				return v
			}
			return id
		}
		if slot(target, targetID) != slot(repl, replacementID) {
			return errDefer
		}
		t, err := threadsTable.One(tx, `WHERE "id" = ?`, threadID)
		if err != nil || t == nil {
			return errDefer
		}
		meta, ok := spreadBase(t.Val("metadata"))
		if !ok {
			return errDefer
		}
		path := []any{}
		if p, ok := meta.Val("activePath").([]any); ok {
			path = append(path, p...)
		}
		at := -1
		for i, id := range path {
			if id == targetID {
				return errDefer
			}
			if id == replacementID && at < 0 {
				at = i
			}
		}
		if at < 0 {
			return errDefer
		}
		tails, ok := spreadBase(meta.Val("savedTails"))
		if !ok {
			return errDefer
		}
		restored := []any{}
		if tl, ok := tails.Val(targetID).([]any); ok {
			restored = tl
		}
		next := append(append(append([]any{}, path[:at]...), targetID), restored...)
		tails.Delete(targetID)
		tails.Delete(replacementID)
		meta.Set("activePath", next)
		meta.Set("savedTails", tails)
		u := jsonx.NewObject()
		u.Set("metadata", meta)
		if row, err := updateRow(tx, threadID, u, false); err != nil || row == nil {
			return errDefer
		}
		res, err := tx.ExecContext(ctx, `DELETE FROM "chat_messages" WHERE "id" = ?`, replacementID)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return errDefer
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM gallery_images WHERE message_id = ?`, replacementID); err != nil {
			return err
		}
		deleteMessageFTS(ctx, tx, replacementID)
		tx.ExecContext(ctx, `DELETE FROM reference_links WHERE message_id = ?`, replacementID) //nolint:errcheck
		thread, err = threadsTable.One(tx, `WHERE "id" = ?`, threadID)
		return err
	})
	if err != nil {
		return nil
	}
	return thread
}
