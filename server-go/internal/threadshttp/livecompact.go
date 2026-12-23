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
	// EarlierBubbleIDs are the bubbles the turn wrote before a steer moved it
	// on to BubbleID, oldest first.
	EarlierBubbleIDs []string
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
	// OnlyIfLast writes nothing once the path goes on past the bubble: a
	// stopped turn's thread may have its next message already, and the
	// indicator, which goes at the path's end, would come after it.
	OnlyIfLast bool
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
	var w liveWritten
	err = writeTx(ctx, db, func(tx *sql.Tx) error {
		var err error
		w, err = liveCompactionTx(ctx, tx, in)
		return err
	})
	if err != nil {
		if !errors.Is(err, errLiveNotPersisted) {
			log.Printf("[AutoCompact] Failed to persist live-only compaction at turn end: %v", err)
		}
		return false
	}
	for _, id := range w.marked {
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
	if push == nil || s.Reindex == nil || !s.cronPostIndexed(ctx, db, in.ThreadID, w.indicatorID, push) {
		if _, err := s.threadsRT(ctx, "notice-added", "threadId", in.ThreadID, "messageId", w.indicatorID); err != nil {
			log.Printf("[local-finish] thread %s: Node's index and broadcast of %s did not answer: %v", in.ThreadID, w.indicatorID, err)
		}
	}
	bubbleMarked := 0
	if w.keepFromPart > 0 {
		bubbleMarked = 1
	}
	orig, _ := in.Live.Val("originalTokens").(float64)
	comp, _ := in.Live.Val("compactedTokens").(float64)
	log.Printf("[AutoCompact] Persisted live compaction at turn end: %d rows marked, bubble %s keeps parts from %d/%d. Tokens: %s -> %s",
		len(w.marked)-bubbleMarked, w.bubbleID, w.keepFromPart, w.partCount, jsonx.FormatNumber(orig), jsonx.FormatNumber(comp))
	return true
}

// liveWritten is what liveCompactionTx wrote: the rows it marked, the
// indicator, and the bubble the kept tail starts in, from which of its parts.
type liveWritten struct {
	marked                  []string
	indicatorID, bubbleID   string
	keepFromPart, partCount int
}

// liveBubble is one of the turn's assistant rows: its step starts, and the
// tool calls each step made.
type liveBubble struct {
	id         string
	parts      int
	stepStarts []int
	callStep   map[string]int // tool call id -> the part its step starts at
}

// stepOf is the part the step that made this tool call starts at; -1: not
// in this bubble.
func (b *liveBubble) stepOf(toolCallID string) int {
	if at, ok := b.callStep[toolCallID]; ok && toolCallID != "" {
		return at
	}
	return -1
}

// readLiveBubble is nil for a row that isn't there.
func readLiveBubble(tx *sql.Tx, id string) (*liveBubble, error) {
	row, err := messagesTable.One(tx, `WHERE "id" = ?`, id)
	if err != nil || row == nil {
		return nil, err
	}
	b := &liveBubble{id: id, callStep: map[string]int{}}
	msg, ok := jsonx.AsObject(row.Val("message"))
	if !ok {
		return b, nil
	}
	parts, ok := msg.Val("parts").([]any)
	if !ok && jsonx.Truthy(msg.Val("parts")) {
		return nil, errors.New("the bubble's parts are not an array")
	}
	b.parts = len(parts)
	step := 0
	for i, p := range parts {
		o, _ := jsonx.AsObject(p)
		if o == nil {
			continue
		}
		if o.Val("type") == "step-start" {
			step = i
			b.stepStarts = append(b.stepStarts, i)
		}
		if call, ok := o.Val("toolCallId").(string); ok {
			if _, seen := b.callStep[call]; !seen {
				b.callStep[call] = step
			}
		}
	}
	return b, nil
}

func liveCompactionTx(ctx context.Context, tx *sql.Tx, in LiveCompaction) (w liveWritten, err error) {
	live := in.Live
	bubble, err := readLiveBubble(tx, in.BubbleID)
	if err != nil {
		return
	}
	if bubble == nil {
		log.Printf("[AutoCompact] Live compaction not persisted: bubble %s not found", in.BubbleID)
		err = errLiveNotPersisted
		return
	}
	// A steered turn's steps go on in a new bubble after each steer; the
	// kept tail may start in any of them (postmortem/412).
	var turnBubbles []*liveBubble
	for _, id := range in.EarlierBubbleIDs {
		b, e := readLiveBubble(tx, id)
		if e != nil {
			err = e
			return
		}
		if b != nil { // nil: steered before it had anything to keep
			turnBubbles = append(turnBubbles, b)
		}
	}
	turnBubbles = append(turnBubbles, bubble)
	keepFromStep, _ := live.Val("keepFromStep").(float64)
	step := -1
	if keepFromStep >= 0 && keepFromStep == float64(int(keepFromStep)) {
		step = int(keepFromStep)
	}
	anchor, _ := live.Val("anchorToolCallId").(string)
	keep, steps := -1, 0 // the index in turnBubbles of the one the tail starts in
	keepFromPart := -1
	for i, b := range turnBubbles {
		steps += len(b.stepStarts)
		if from := b.stepOf(anchor); from >= 0 && keep < 0 {
			keep, keepFromPart = i, from
		}
		if step >= 0 && step < len(b.stepStarts) {
			if at := b.stepStarts[step]; keep < 0 || (keep == i && at < keepFromPart) {
				keep, keepFromPart = i, at
			}
			if from := b.stepOf(anchor); from >= 0 && from != b.stepStarts[step] {
				log.Printf("[AutoCompact] Live compaction kept tail on bubble %s starts at step %s (part %d); its first tool call %s is at part %d; keeping from part %d",
					b.id, jsonx.FormatNumber(keepFromStep), b.stepStarts[step], anchor, from, keepFromPart)
			}
		}
		if step >= 0 {
			step -= len(b.stepStarts) // counted over the whole turn
		}
	}
	if keepFromPart < 0 {
		name := anchor
		if name == "" {
			name = "(none)"
		}
		log.Printf("[AutoCompact] Live compaction not persisted: kept-tail anchor %s is not in bubble %s and step %s is past its %d steps",
			name, in.BubbleID, jsonx.FormatNumber(keepFromStep), steps)
		err = errLiveNotPersisted
		return
	}
	kept := turnBubbles[keep]
	w.bubbleID, w.keepFromPart, w.partCount = kept.id, keepFromPart, kept.parts

	thread, err := threadsTable.One(tx, `WHERE "id" = ?`, in.ThreadID)
	if err != nil {
		return
	}
	var activePath map[string]bool
	folded := map[string]bool{} // this turn's rows before the kept bubble: its earlier bubbles and the steers between
	if thread != nil {
		if meta, _ := jsonx.AsObject(thread.Val("metadata")); meta != nil {
			if ap, ok := meta.Val("activePath").([]any); ok {
				activePath = make(map[string]bool, len(ap))
				last := ""
				inTurn := false
				for _, v := range ap {
					s, ok := v.(string)
					if !ok {
						continue
					}
					activePath[s] = true
					last = s
					inTurn = (inTurn || s == turnBubbles[0].id) && s != kept.id
					if inTurn {
						folded[s] = true
					}
				}
				if in.OnlyIfLast && last != in.BubbleID {
					log.Printf("[AutoCompact] Live compaction not persisted: thread %s went on past the stopped bubble %s", in.ThreadID, in.BubbleID)
					err = errLiveNotPersisted
					return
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
		if id == kept.id || (meta != nil && jsonx.Truthy(meta.Val("isCompacted"))) {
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
		if !history[uiID] && !thisTurnIndicator && !folded[id] {
			continue
		}
		w.marked = append(w.marked, id)
	}
	if keepFromPart > 0 {
		w.marked = append(w.marked, kept.id)
	}
	// A lone surrogate in a row Go would rewrite is Node's to keep.
	if bad, e := surrogateCols(tx, w.marked); e != nil || bad {
		log.Printf("[local-finish] thread %s: gap: a compacted row holds a lone surrogate; the live compaction is not persisted", in.ThreadID)
		err = errLiveNotPersisted
		return
	}
	for _, id := range w.marked {
		patch := jsonx.NewObject()
		if id == kept.id && keepFromPart > 0 {
			patch.Set("compactedPartsBefore", keepFromPart)
		} else {
			patch.Set("isCompacted", true)
		}
		if err = mergeMessageMetadata(ctx, tx, id, patch); err != nil {
			return
		}
	}

	idsAny := make([]any, len(w.marked))
	for i, id := range w.marked {
		idsAny[i] = id
	}
	uiID := "compaction-" + strconv.FormatInt(time.Now().UnixMilli(), 10)
	part := jsonx.NewObject()
	part.Set("type", "text")
	part.Set("text", in.Text(len(w.marked)))
	msg := jsonx.NewObject()
	msg.Set("id", uiID)
	msg.Set("role", "assistant")
	msg.Set("parts", []any{part})
	meta := jsonx.NewObject()
	meta.Set("isCompactionIndicator", true)
	meta.Set("compactedMessageCount", len(w.marked))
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
	w.indicatorID = in.ThreadID + "--" + uiID
	err = msgtree.InsertTx(ctx, tx, msgtree.Request{
		ThreadID: in.ThreadID,
		Row: msgtree.Row{
			ID:       w.indicatorID,
			Message:  jsonx.MarshalString(msg),
			Metadata: jsonx.MarshalString(meta),
			SlotID:   w.indicatorID,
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
