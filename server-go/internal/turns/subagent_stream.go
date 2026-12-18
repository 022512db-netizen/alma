package turns

// G32c, part 1: server.ts handleSubagentStreamEvent in Go, for a Task
// subagent run Node holds no side of (a Node-less turn's Task). The run's
// progress (subagent_message_added / _delta / _completed) goes out on
// /ws/threads with the renderer-bound copies' tool outputs capped as Node
// caps them (truncateMessageForStorage, truncateDeltasForBroadcast), and
// the subagent's row is written as Node writes it:
//
//   - added: addMessage(threadId, {id, role, parts}, {parentToolCallId,
//     metadata: {subagentTaskId, subagentParentMessageId}}) — the insert
//     (no parent, its own slot, depth 0, the thread's updated_at), or the
//     update of a row that exists; the gallery sync; FTS;
//   - delta: the deltas applied in seq order on the accumulator
//     (applyDeltaToPartsArray), and at most once a second
//     updateMessageContent of the truncated message (no FTS);
//   - completed: updateMessageContent of the truncated final message, with
//     FTS; the accumulator goes.
//
// updateMessageContent answers undefined for a missing row (no throw), so a
// delta or completed with no row writes nothing, as Node's does.
// persistUIMessageImages is prepareImageRow's; a message it cannot
// reproduce is stored as it is (the legacy-image migration converts it).
// The accumulators also answer GET /api/threads/:threadId/subagents/live
// (getLiveSubagentSnapshots) for these runs.

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

// subagentStreamCtx is SubagentStreamContext.
type subagentStreamCtx struct {
	TaskID            string
	ThreadID          string
	ParentMessageID   string
	ParentToolCallID  string
	SubagentMessageID string
	// Model and Effort: what the run got ("providerId:modelId"; "" = the
	// provider's default effort), for the Task card (Discord: xiaoyumuxi).
	Model  string
	Effort string
}

func (c subagentStreamCtx) js() *jsjson.Object {
	var tc any = jsjson.Undefined
	if c.ParentToolCallID != "" {
		tc = c.ParentToolCallID
	}
	o := jsjson.Obj("taskId", c.TaskID, "threadId", c.ThreadID, "parentMessageId", c.ParentMessageID, "parentToolCallId", tc, "subagentMessageId", c.SubagentMessageID)
	if c.Model != "" {
		o.Set("model", c.Model)
	}
	if c.Effort != "" {
		o.Set("reasoningEffort", c.Effort)
	}
	return o
}

// subagentStream is one subagent message's stream: Node's accumulator and
// the writes and broadcasts made from it.
type subagentStream struct {
	r     *Runner
	ctx   subagentStreamCtx
	spill *resultCleaner // storage truncation's spill (tool "storage")

	mu        sync.Mutex
	parts     []any // nil until added or the first delta
	live      bool  // an accumulator exists (added, or a delta)
	lastSeq   float64
	pending   map[float64]*jsjson.Object
	lastWrite time.Time
	logged    bool
}

const maxSubagentPendingDeltas = 512

func (r *Runner) newSubagentStream(c subagentStreamCtx, overflowDir string, overflow bool) *subagentStream {
	return &subagentStream{r: r, ctx: c, spill: &resultCleaner{tool: "storage", dir: overflowDir, spill: overflow}}
}

// storageSuffix is storageTruncationSuffix.
func (s *subagentStream) storageSuffix(value, field string) string {
	pointer := ""
	if !strings.Contains(value, "[alma compacted") && s.spill != nil {
		if sp := s.spill.spillOverflow(field, value, 0); sp != nil {
			pointer = "; full output saved to " + sp.path + " — read it with Read offset/limit or grep"
		}
	}
	return fmt.Sprintf("\n\n[TRUNCATED for storage: %d → %d chars%s]", utf16Len(value), storedToolOutputMax, pointer)
}

var storageTruncateKeys = []string{"stdout", "stderr", "content", "result", "data", "text"}

// truncateField is truncateFieldForStorage; changed false answers v itself.
func (s *subagentStream) truncateField(v any) (any, bool) {
	switch x := v.(type) {
	case string:
		if utf16Len(x) > storedToolOutputMax {
			return cutUnits(x, storedToolOutputMax) + s.storageSuffix(x, "output"), true
		}
		return v, false
	case *jsjson.Object:
		if b, _ := x.Get("is_image"); b == true {
			if _, ok := x.Get("image_base64"); ok {
				if _, str := mustGet(x, "image_base64").(string); str {
					return v, false
				}
			}
		}
		if content, ok := x.Get("content"); ok {
			if list, ok := content.([]any); ok {
				for _, c := range list {
					if co, ok := c.(*jsjson.Object); ok && co.GetString("type") == "image" {
						if _, str := mustGet(co, "data").(string); str {
							return v, false
						}
					}
				}
			}
		}
		var out *jsjson.Object
		for _, k := range storageTruncateKeys {
			str, ok := mustGet(x, k).(string)
			if !ok || utf16Len(str) <= storedToolOutputMax {
				continue
			}
			if out == nil {
				out = x.Clone()
			}
			out.Set(k, cutUnits(str, storedToolOutputMax)+s.storageSuffix(str, k))
		}
		if out != nil {
			return out, true
		}
		return s.truncateWhole(v)
	case []any:
		return s.truncateWhole(v)
	}
	return v, false
}

// truncateWhole is truncateFieldForStorage's serialized-size check.
func (s *subagentStream) truncateWhole(v any) (any, bool) {
	b, err := jsjson.Marshal(v)
	if err != nil {
		return v, false
	}
	str := string(b)
	n := utf16Len(str)
	if n > storedToolOutputMax*2 {
		return cutUnits(str, storedToolOutputMax) + fmt.Sprintf("\n\n[TRUNCATED for storage: %d chars]", n), true
	}
	return v, false
}

// storageExempt is STORAGE_TRUNCATE_EXEMPT_TOOL_PREFIXES.
func storageExempt(partType string) bool { return strings.HasPrefix(partType, "tool-computer-use__") }

// truncateMessage is truncateMessageForStorage; msg itself when nothing
// changed.
func (s *subagentStream) truncateMessage(msg *jsjson.Object) *jsjson.Object {
	if msg == nil || msg.GetString("role") != "assistant" {
		return msg
	}
	parts, ok := mustGet(msg, "parts").([]any)
	if !ok {
		return msg
	}
	var out []any
	for i, p := range parts {
		po, ok := p.(*jsjson.Object)
		if !ok {
			continue
		}
		typ := po.GetString("type")
		if !strings.HasPrefix(typ, "tool-") || storageExempt(typ) {
			continue
		}
		output, has := po.Get("output")
		if !has || jsjson.IsUndefined(output) {
			continue
		}
		t, changed := s.truncateField(output)
		if !changed {
			continue
		}
		if out == nil {
			out = append([]any(nil), parts...)
		}
		np := po.Clone()
		np.Set("output", t)
		out[i] = np
	}
	if out == nil {
		return msg
	}
	m := msg.Clone()
	m.Set("parts", out)
	return m
}

// broadcastExempt is isBroadcastTruncateExempt.
func broadcastExempt(partType any) bool {
	t, ok := partType.(string)
	return ok && (!strings.HasPrefix(t, "tool-") || storageExempt(t))
}

// truncateDeltas is truncateDeltasForBroadcast over the accumulator's parts
// as they were before these deltas.
func (s *subagentStream) truncateDeltas(deltas []any, partTypeAt func(int) any) []any {
	var out []any
	for i, d := range deltas {
		do, ok := d.(*jsjson.Object)
		if !ok {
			continue
		}
		var nd *jsjson.Object
		switch do.GetString("type") {
		case "tool_output_set":
			output, has := do.Get("output")
			if !has || jsjson.IsUndefined(output) {
				continue
			}
			idx, _ := mustGet(do, "partIndex").(float64)
			if broadcastExempt(partTypeAt(int(idx))) {
				continue
			}
			if t, changed := s.truncateField(output); changed {
				nd = do.Clone()
				nd.Set("output", t)
			}
		case "part_add":
			part, ok := mustGet(do, "part").(*jsjson.Object)
			if !ok {
				continue
			}
			output, has := part.Get("output")
			if !has || jsjson.IsUndefined(output) || broadcastExempt(mustGet(part, "type")) {
				continue
			}
			if t, changed := s.truncateField(output); changed {
				np := part.Clone()
				np.Set("output", t)
				nd = do.Clone()
				nd.Set("part", np)
			}
		}
		if nd == nil {
			continue
		}
		if out == nil {
			out = append([]any(nil), deltas...)
		}
		out[i] = nd
	}
	if out == nil {
		return deltas
	}
	return out
}

func partIndexOf(d *jsjson.Object) (int, bool) {
	f, ok := mustGet(d, "partIndex").(float64)
	if !ok || f != float64(int(f)) {
		return 0, false
	}
	return int(f), true
}

// applyDelta is applyDeltaToPartsArray.
func applyDelta(parts []any, d *jsjson.Object) []any {
	at := func() *jsjson.Object {
		i, ok := partIndexOf(d)
		if !ok || i < 0 || i >= len(parts) {
			return nil
		}
		p, _ := parts[i].(*jsjson.Object)
		return p
	}
	switch d.GetString("type") {
	case "text_append":
		if p := at(); p != nil && (p.GetString("type") == "text" || p.GetString("type") == "reasoning") {
			p.Set("text", jsToString(jsOr(mustGet(p, "text"), ""))+jsToString(mustGet(d, "text")))
		}
	case "text_done":
		if p := at(); p != nil {
			p.Set("state", "done")
		}
	case "part_add":
		part, _ := d.Get("part")
		cloned := cloneJS(part)
		if po, ok := cloned.(*jsjson.Object); ok {
			if tc := po.GetString("toolCallId"); tc != "" {
				dup := false
				for _, existing := range parts {
					if eo, ok := existing.(*jsjson.Object); ok && eo.GetString("toolCallId") == tc {
						dup = true
						break
					}
				}
				if dup {
					break
				}
			}
		}
		if idx, ok := partIndexOf(d); ok && idx >= 0 && idx < len(parts) {
			break
		}
		parts = append(parts, cloned)
	case "part_update":
		i, ok := partIndexOf(d)
		if !ok {
			break
		}
		if id := d.GetString("toolCallId"); i == -1 && id != "" {
			for j, p := range parts {
				if po, ok := p.(*jsjson.Object); ok && po.GetString("toolCallId") == id {
					i = j
					break
				}
			}
		}
		if i < 0 || i >= len(parts) {
			break
		}
		p, ok := parts[i].(*jsjson.Object)
		u, uok := mustGet(d, "updates").(*jsjson.Object)
		if ok && uok {
			for _, k := range u.Keys() {
				p.Set(k, cloneJS(mustGet(u, k)))
			}
		}
	case "tool_input_append":
		p := at()
		if p == nil || !strings.HasPrefix(p.GetString("type"), "tool-") {
			break
		}
		in, has := p.Get("input")
		if !has || in == nil || in == false || in == "" || jsjson.IsUndefined(in) {
			in = jsjson.NewObject()
			p.Set("input", in)
		}
		if io, ok := in.(*jsjson.Object); ok {
			key := jsToString(mustGet(d, "inputKey"))
			io.Set(key, jsToString(jsOr(mustGet(io, key), ""))+jsToString(mustGet(d, "text")))
		}
	case "tool_output_set":
		p := at()
		if p == nil || !strings.HasPrefix(p.GetString("type"), "tool-") {
			break
		}
		p.Set("output", cloneJS(mustGet(d, "output")))
		p.Set("state", mustGet(d, "state"))
		if e, ok := d.Get("errorText"); ok && jsTruthy(e) {
			p.Set("errorText", e)
		}
	}
	return parts
}

// cloneJS is structuredClone of a decoded value.
func cloneJS(v any) any {
	switch x := v.(type) {
	case *jsjson.Object:
		o := jsjson.NewObject()
		for _, k := range x.Keys() {
			o.Set(k, cloneJS(mustGet(x, k)))
		}
		return o
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = cloneJS(e)
		}
		return out
	}
	return v
}

func (s *subagentStream) broadcast(typ string, data *jsjson.Object) {
	if s.r.Threads == nil {
		return
	}
	raw, err := jsjson.Marshal(data)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), bridgeCallTimeout)
	defer cancel()
	if err := s.r.Threads.Broadcast(ctx, typ, json.RawMessage(raw), nil); err != nil {
		log.Printf("[subagent %s] %s broadcast: %v", s.ctx.TaskID, typ, err)
	}
}

// Added is subagent_message_added.
func (s *subagentStream) Added(message *jsjson.Object) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.broadcast("subagent_message_added", jsjson.Obj("context", s.ctx.js(), "message", s.truncateMessage(message)))
	if s.ctx.ParentToolCallID == "" {
		return
	}
	parts, _ := mustGet(message, "parts").([]any)
	if parts == nil {
		parts = []any{}
	}
	s.parts, s.live, s.lastSeq, s.pending, s.lastWrite = cloneJS(parts).([]any), true, 0, nil, time.Time{}
	s.r.subStreams.Store(s.ctx.SubagentMessageID, s)
	// The insert stores the parts as they came (no storage truncation).
	s.writeRow(jsjson.Obj("id", s.ctx.SubagentMessageID, "role", "assistant", "parts", parts), true, true)
}

// Delta is subagent_message_delta.
func (s *subagentStream) Delta(deltas []any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	parts := s.parts
	sent := s.truncateDeltas(deltas, func(i int) any {
		if i < 0 || i >= len(parts) {
			return nil
		}
		if p, ok := parts[i].(*jsjson.Object); ok {
			v, _ := p.Get("type")
			return v
		}
		return nil
	})
	s.broadcast("subagent_message_delta", jsjson.Obj("context", s.ctx.js(), "deltas", sent))
	if s.ctx.ParentToolCallID == "" {
		return
	}
	if !s.live {
		s.parts, s.live = []any{}, true
		s.r.subStreams.Store(s.ctx.SubagentMessageID, s)
	}
	sorted := make([]*jsjson.Object, 0, len(deltas))
	for _, d := range deltas {
		if do, ok := d.(*jsjson.Object); ok {
			sorted = append(sorted, do)
		}
	}
	seqOf := func(d *jsjson.Object) float64 { f, _ := mustGet(d, "seq").(float64); return f }
	sort.SliceStable(sorted, func(i, j int) bool { return seqOf(sorted[i]) < seqOf(sorted[j]) })
	isOutOfBand := func(d *jsjson.Object) bool {
		typ := d.GetString("type")
		if typ == "tool_output_streaming" {
			return true
		}
		idx, ok := partIndexOf(d)
		return typ == "part_update" && ok && idx == -1 && d.GetString("toolCallId") != ""
	}
	for _, d := range sorted {
		if isOutOfBand(d) {
			s.parts = applyDelta(s.parts, d)
			continue
		}
		seq := seqOf(d)
		if seq <= s.lastSeq {
			continue
		}
		if s.lastSeq > 0 && seq > s.lastSeq+1 {
			if s.pending == nil {
				s.pending = make(map[float64]*jsjson.Object)
			}
			if len(s.pending) < maxSubagentPendingDeltas {
				s.pending[seq] = d
			}
			continue
		}
		s.parts = applyDelta(s.parts, d)
		s.lastSeq = seq
		for len(s.pending) > 0 {
			next, ok := s.pending[s.lastSeq+1]
			if !ok {
				break
			}
			delete(s.pending, s.lastSeq+1)
			s.parts = applyDelta(s.parts, next)
			s.lastSeq = seqOf(next)
		}
	}
	if now := time.Now(); now.Sub(s.lastWrite) >= time.Second {
		s.lastWrite = now
		msg := jsjson.Obj("id", s.ctx.SubagentMessageID, "role", "assistant", "parts", s.parts)
		s.writeRow(s.truncateMessage(msg), false, false)
	}
}

// Completed is subagent_message_completed; final may be nil.
func (s *subagentStream) Completed(final *jsjson.Object) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data := jsjson.Obj("context", s.ctx.js(), "deltas", []any{})
	if final != nil {
		data.Set("finalMessage", s.truncateMessage(final))
	}
	s.broadcast("subagent_message_completed", data)
	if final != nil && s.ctx.ParentToolCallID != "" {
		s.writeRow(s.truncateMessage(final), false, true)
	}
	s.live = false
	s.pending = nil
	s.r.subStreams.CompareAndDelete(s.ctx.SubagentMessageID, s)
}

// snapshot is one getLiveSubagentSnapshots entry.
func (s *subagentStream) snapshot() *jsjson.Object {
	s.mu.Lock()
	defer s.mu.Unlock()
	msg := jsjson.Obj("id", s.ctx.SubagentMessageID, "role", "assistant", "parts", cloneJS(s.parts))
	return jsjson.Obj("context", s.ctx.js(), "lastSeq", s.lastSeq, "message", s.truncateMessage(msg))
}

// LiveSubagentSnapshots is getLiveSubagentSnapshots for the runs Go
// streams: the thread's in-flight subagent transcripts.
func (r *Runner) LiveSubagentSnapshots(threadID string) []any {
	out := []any{}
	r.subStreams.Range(func(_, v any) bool {
		if s := v.(*subagentStream); s.ctx.ThreadID == threadID {
			out = append(out, s.snapshot())
		}
		return true
	})
	return out
}

// HasLiveSubagents reports whether Go streams a subagent of the thread.
func (r *Runner) HasLiveSubagents(threadID string) bool {
	found := false
	r.subStreams.Range(func(_, v any) bool {
		found = v.(*subagentStream).ctx.ThreadID == threadID
		return !found
	})
	return found
}

// LiveSubagentThreads returns the sorted unique thread IDs that currently have
// at least one live streaming subagent in Go.
func (r *Runner) LiveSubagentThreads() []string {
	seen := map[string]bool{}
	r.subStreams.Range(func(_, v any) bool {
		if tid := v.(*subagentStream).ctx.ThreadID; tid != "" {
			seen[tid] = true
		}
		return true
	})
	if len(seen) == 0 {
		return nil
	}
	out := make([]string, 0, len(seen))
	for tid := range seen {
		out = append(out, tid)
	}
	sort.Strings(out)
	return out
}

// writeRow is addMessage (insert true: the row is inserted when missing)
// or updateMessageContent (a missing row is left missing); fts reindexes.
func (s *subagentStream) writeRow(msg *jsjson.Object, insert, fts bool) {
	if s.r.DB == nil {
		return
	}
	db := s.r.DB()
	if db == nil {
		return
	}
	norm, err := jsjson.Marshal(msg)
	if err != nil {
		return
	}
	stored := norm
	var img *imageRow
	if rowImagesInGo() {
		if img = s.r.prepareImageRow(norm); img != nil {
			stored = img.stored
		}
	}
	id := s.ctx.ThreadID + "--" + s.ctx.SubagentMessageID
	ctx, cancel := context.WithTimeout(context.Background(), bridgeCallTimeout)
	defer cancel()
	wrote, err := func() (bool, error) {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return false, err
		}
		defer tx.Rollback()
		now := taskNow()
		var exists int
		err = tx.QueryRowContext(ctx, `SELECT 1 FROM chat_messages WHERE id = ?`, id).Scan(&exists)
		switch {
		case err == sql.ErrNoRows:
			if !insert {
				return false, nil
			}
			mo := jsjson.Obj("subagentTaskId", s.ctx.TaskID, "subagentParentMessageId", s.ctx.ParentMessageID)
			if s.ctx.Model != "" {
				mo.Set("subagentModel", s.ctx.Model)
			}
			if s.ctx.Effort != "" {
				mo.Set("subagentEffort", s.ctx.Effort)
			}
			meta, _ := jsjson.Marshal(mo)
			if _, err := tx.ExecContext(ctx, `INSERT INTO chat_messages (id, thread_id, parent_id, slot_id, depth, parent_tool_call_id, message, timestamp, metadata, created_at, updated_at)
				VALUES (?, ?, NULL, ?, 0, ?, ?, ?, ?, ?, ?)`, id, s.ctx.ThreadID, id, s.ctx.ParentToolCallID, string(stored), now, string(meta), now, now); err != nil {
				return false, err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE chat_threads SET updated_at = ? WHERE id = ?`, now, s.ctx.ThreadID); err != nil {
				return false, err
			}
		case err != nil:
			return false, err
		case insert:
			// addMessage's update path: the message only.
			if _, err := tx.ExecContext(ctx, `UPDATE chat_messages SET message = ? WHERE id = ?`, string(stored), id); err != nil {
				return false, err
			}
		default:
			if _, err := tx.ExecContext(ctx, `UPDATE chat_messages SET message = ?, updated_at = ? WHERE id = ?`, string(stored), now, id); err != nil {
				return false, err
			}
		}
		if img != nil {
			if err := img.syncGallery(ctx, tx, s.ctx.ThreadID, id); err != nil {
				return false, err
			}
		} else if _, err := tx.ExecContext(ctx, `DELETE FROM gallery_images WHERE message_id = ?`, id); err != nil {
			return false, err
		}
		return true, tx.Commit()
	}()
	if err != nil {
		log.Printf("[Server] Failed to save subagent message %s: %v", id, err)
		return
	}
	if !wrote {
		return
	}
	if fts && s.r.RowReindex != nil {
		if _, err := s.r.RowReindex(ctx, db, id); err != nil {
			log.Printf("Error updating FTS for message: %v", err)
		}
	}
	if !s.logged {
		s.logged = true
		log.Printf("[subagent %s] row %s written in Go", s.ctx.TaskID, id)
	}
}
