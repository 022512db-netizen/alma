package threadshttp

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/alma/server-go/internal/compaction"
	"github.com/yetone/alma/server-go/internal/dbrow"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/msgtree"
)

// LiveCompaction is server.ts persistLiveCompactionAtTurnEnd for a Node-less
// turn (G7 (d) step 4 part 2): a mid-turn compaction that only lived in the
// model's messages is written once the bubble is final. In one transaction
// (CLAUDE.md rule 9) the turn's history rows on the active path (and the
// indicators this turn made) are marked isCompacted, the bubble keeps its
// parts from the kept tail's first step (compactedPartsBefore), and the
// indicator row is appended to the path. Then message_updated for each
// marked row and the indicator's index and message_added.
type LiveCompaction struct {
	ThreadID string
	BubbleID string
	// Live is LiveTurnCompaction: summary, originalTokens,
	// compactedTokens, anchorToolCallId, keepFromStep.
	Live *jsonx.Object
	// HistoryUIIDs is uiMessagesForCompaction's ids.
	HistoryUIIDs    []string
	TurnStartedAtMs float64
	// Truncated is isTruncationSummary(live.summary); Text the indicator's
	// text for the marked count (compactionIndicatorText).
	Truncated bool
	Text      func(count int) string
}

var errLiveNotPersisted = errors.New("not persisted")

// PersistLiveCompaction writes it; false: nothing was written (logged as
// Node logs it, or Node's catch).
func (s *Service) PersistLiveCompaction(ctx context.Context, in LiveCompaction, push func(ctx context.Context, typ string, data any) error) bool {
	db, err := s.db()
	if err != nil {
		log.Printf("[AutoCompact] Failed to persist live-only compaction at turn end: %v", err)
		return false
	}
	var marked []string
	var indicatorID string
	var keepFromPart, partCount int
	err = writeTx(ctx, db, func(tx *sql.Tx) error {
		var err error
		marked, indicatorID, keepFromPart, partCount, err = liveCompactionTx(ctx, tx, in)
		return err
	})
	if err != nil {
		if !errors.Is(err, errLiveNotPersisted) {
			log.Printf("[AutoCompact] Failed to persist live-only compaction at turn end: %v", err)
		}
		return false
	}
	for _, id := range marked {
		// enrichMessageForBroadcast: tool parts (the bubble always has one)
		// and rows with images are turnRowForBroadcast's.
		row, ok := s.enrichedRow(ctx, db, id)
		if !ok {
			row = s.turnRowForBroadcast(ctx, db, id)
			ok = row != nil
		}
		if !ok || push == nil {
			log.Printf("[local-finish] thread %s: gap: message_updated of the compacted row %s is not one Go broadcasts", in.ThreadID, id)
			continue
		}
		if err := push(ctx, "message_updated", row); err != nil {
			log.Printf("[AutoCompact] thread %s: message_updated of %s: %v", in.ThreadID, id, err)
		}
	}
	if push == nil || s.Reindex == nil || !s.cronPostIndexed(ctx, db, in.ThreadID, indicatorID, push) {
		if _, err := s.threadsRT(ctx, "notice-added", "threadId", in.ThreadID, "messageId", indicatorID); err != nil {
			log.Printf("[local-finish] thread %s: Node's index and broadcast of %s did not answer: %v", in.ThreadID, indicatorID, err)
		}
	}
	bubbleMarked := 0
	if keepFromPart > 0 {
		bubbleMarked = 1
	}
	orig, _ := in.Live.Val("originalTokens").(float64)
	comp, _ := in.Live.Val("compactedTokens").(float64)
	log.Printf("[AutoCompact] Persisted live compaction at turn end: %d rows marked, bubble %s keeps parts from %d/%d. Tokens: %s -> %s",
		len(marked)-bubbleMarked, in.BubbleID, keepFromPart, partCount, jsonx.FormatNumber(orig), jsonx.FormatNumber(comp))
	return true
}

func liveCompactionTx(ctx context.Context, tx *sql.Tx, in LiveCompaction) (marked []string, indicatorID string, keepFromPart, partCount int, err error) {
	live := in.Live
	bubble, err := messagesTable.One(tx, `WHERE "id" = ?`, in.BubbleID)
	if err != nil {
		return
	}
	if bubble == nil {
		log.Printf("[AutoCompact] Live compaction not persisted: bubble %s not found", in.BubbleID)
		err = errLiveNotPersisted
		return
	}
	var parts []any
	if msg, ok := jsonx.AsObject(bubble.Val("message")); ok {
		switch p := msg.Val("parts").(type) {
		case []any:
			parts = p
		case nil:
		default:
			if jsonx.Truthy(p) {
				err = errors.New("the bubble's parts are not an array")
				return
			}
		}
	}
	partCount = len(parts)
	partType := func(i int) string {
		o, _ := jsonx.AsObject(parts[i])
		if o == nil {
			return ""
		}
		s, _ := o.Val("type").(string)
		return s
	}
	var stepStarts []int
	for i := range parts {
		if partType(i) == "step-start" {
			stepStarts = append(stepStarts, i)
		}
	}
	keepFromStep, _ := live.Val("keepFromStep").(float64)
	stepBoundary := -1
	if keepFromStep < float64(len(stepStarts)) && keepFromStep >= 0 && keepFromStep == float64(int(keepFromStep)) {
		stepBoundary = stepStarts[int(keepFromStep)]
	}
	anchor, _ := live.Val("anchorToolCallId").(string)
	toolAnchorPart := -1
	if anchor != "" {
		for i, p := range parts {
			if o, _ := jsonx.AsObject(p); o != nil {
				if id, ok := o.Val("toolCallId").(string); ok && id == anchor {
					toolAnchorPart = i
					break
				}
			}
		}
		if toolAnchorPart >= 0 {
			for toolAnchorPart > 0 && partType(toolAnchorPart) != "step-start" {
				toolAnchorPart--
			}
		}
	}
	keepFromPart = -1
	if toolAnchorPart >= 0 && stepBoundary >= 0 {
		keepFromPart = min(toolAnchorPart, stepBoundary)
		if toolAnchorPart != stepBoundary {
			log.Printf("[AutoCompact] Live compaction kept tail on bubble %s starts at step %s (part %d); its first tool call %s is at part %d; keeping from part %d",
				in.BubbleID, jsonx.FormatNumber(keepFromStep), stepBoundary, anchor, toolAnchorPart, keepFromPart)
		}
	} else if toolAnchorPart >= 0 {
		keepFromPart = toolAnchorPart
	} else {
		keepFromPart = stepBoundary
	}
	if keepFromPart < 0 {
		name := anchor
		if name == "" {
			name = "(none)"
		}
		log.Printf("[AutoCompact] Live compaction not persisted: kept-tail anchor %s is not in bubble %s and step %s is past its %d steps",
			name, in.BubbleID, jsonx.FormatNumber(keepFromStep), len(stepStarts))
		err = errLiveNotPersisted
		return
	}

	thread, err := threadsTable.One(tx, `WHERE "id" = ?`, in.ThreadID)
	if err != nil {
		return
	}
	var activePath map[string]bool
	if thread != nil {
		if meta, _ := jsonx.AsObject(thread.Val("metadata")); meta != nil {
			if ap, ok := meta.Val("activePath").([]any); ok {
				activePath = make(map[string]bool, len(ap))
				for _, v := range ap {
					if s, ok := v.(string); ok {
						activePath[s] = true
					}
				}
			}
		}
	}
	history := make(map[string]bool, len(in.HistoryUIIDs))
	for _, id := range in.HistoryUIIDs {
		history[id] = true
	}
	rows, err := messagesTable.All(tx, `WHERE "thread_id" = ? ORDER BY "timestamp" ASC`, in.ThreadID)
	if err != nil {
		return
	}
	prefix := in.ThreadID + "--"
	for _, v := range rows {
		row, _ := v.(*jsonx.Object)
		if row == nil {
			continue
		}
		id, _ := row.Val("id").(string)
		meta, _ := jsonx.AsObject(row.Val("metadata"))
		if id == in.BubbleID || (meta != nil && jsonx.Truthy(meta.Val("isCompacted"))) {
			continue
		}
		if activePath != nil && !activePath[id] {
			continue
		}
		uiID := strings.Replace(id, prefix, "", 1)
		created, _ := row.Val("createdAt").(string)
		if created == "" {
			created, _ = row.Val("timestamp").(string)
		}
		ms, ok := dateParseISO(created)
		thisTurnIndicator := meta != nil && meta.Val("isCompactionIndicator") == true && ok && ms >= in.TurnStartedAtMs
		if !history[uiID] && !thisTurnIndicator {
			continue
		}
		marked = append(marked, id)
	}
	if keepFromPart > 0 {
		marked = append(marked, in.BubbleID)
	}
	// A lone surrogate in a row Go would rewrite is Node's to keep.
	if bad, e := surrogateCols(tx, marked); e != nil || bad {
		log.Printf("[local-finish] thread %s: gap: a compacted row holds a lone surrogate; the live compaction is not persisted", in.ThreadID)
		err = errLiveNotPersisted
		return
	}
	for _, id := range marked {
		patch := jsonx.NewObject()
		if id == in.BubbleID && keepFromPart > 0 {
			patch.Set("compactedPartsBefore", keepFromPart)
		} else {
			patch.Set("isCompacted", true)
		}
		if err = mergeMessageMetadata(ctx, tx, id, patch); err != nil {
			return
		}
	}

	idsAny := make([]any, len(marked))
	for i, id := range marked {
		idsAny[i] = id
	}
	uiID := "compaction-" + strconv.FormatInt(time.Now().UnixMilli(), 10)
	part := jsonx.NewObject()
	part.Set("type", "text")
	part.Set("text", in.Text(len(marked)))
	msg := jsonx.NewObject()
	msg.Set("id", uiID)
	msg.Set("role", "assistant")
	msg.Set("parts", []any{part})
	meta := jsonx.NewObject()
	meta.Set("isCompactionIndicator", true)
	meta.Set("compactedMessageCount", len(marked))
	meta.Set("compactedMessageIds", idsAny)
	meta.Set("compactionSummary", live.Val("summary"))
	meta.Set("originalTokens", live.Val("originalTokens"))
	meta.Set("compactedTokens", live.Val("compactedTokens"))
	meta.Set("liveTurnMessageId", in.BubbleID)
	if in.Truncated {
		meta.Set("compactionTruncated", true)
	}
	// Old tool outputs this turn's compaction cleared (compaction/toolclear.go).
	if through, ok := live.Val(compaction.ToolOutputsClearedKey).(string); ok && through != "" {
		meta.Set(compaction.ToolOutputsClearedKey, through)
	}
	indicatorID = in.ThreadID + "--" + uiID
	err = msgtree.InsertTx(ctx, tx, msgtree.Request{
		ThreadID: in.ThreadID,
		Row: msgtree.Row{
			ID:       indicatorID,
			Message:  jsonx.MarshalString(msg),
			Metadata: jsonx.MarshalString(meta),
			SlotID:   indicatorID,
		},
		AppendToActivePath: true,
		ParentFromPath:     true,
		Role:               "assistant",
	})
	return
}

// mergeMessageMetadata is updateMessageMetadata inside tx: {...current,
// ...patch} (usage spread too), updated_at now; a missing row writes nothing.
func mergeMessageMetadata(ctx context.Context, tx *sql.Tx, id string, patch *jsonx.Object) error {
	row, err := messagesTable.One(tx, `WHERE "id" = ?`, id)
	if err != nil || row == nil {
		return err
	}
	meta, ok := spreadBase(row.Val("metadata"))
	if !ok {
		return errors.New("metadata of " + id + " is not an object")
	}
	for _, k := range patch.Keys() {
		meta.Set(k, patch.Val(k))
	}
	if u := meta.Val("usage"); jsonx.Truthy(u) {
		uo, ok := jsonx.AsObject(u)
		if !ok {
			return errors.New("usage of " + id + " is not an object")
		}
		meta.Set("usage", uo.Clone())
	}
	_, err = tx.ExecContext(ctx, `UPDATE "chat_messages" SET "metadata" = ?, "updated_at" = ? WHERE "chat_messages"."id" = ?`,
		string(jsonx.Marshal(meta)), dbrow.Now(), id)
	return err
}

// dateParseISO is Date.parse of the ISO strings the rows hold.
func dateParseISO(s string) (float64, bool) {
	for _, f := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.000Z07:00", "2006-01-02T15:04:05"} {
		if t, err := time.Parse(f, s); err == nil {
			return float64(t.UnixMilli()), true
		}
	}
	return 0, false
}
