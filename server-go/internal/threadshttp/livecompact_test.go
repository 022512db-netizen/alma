package threadshttp

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func liveObj(t *testing.T, s string) *jsonx.Object {
	t.Helper()
	v, err := jsonx.Parse([]byte(s))
	o, ok := jsonx.AsObject(v)
	if err != nil || !ok {
		t.Fatalf("live %s: %v", s, err)
	}
	return o
}

// TestPersistLiveCompaction: persistLiveCompactionRows — the turn's history
// rows on the active path and this turn's indicators are marked, an
// already-compacted row, an off-path row and an older indicator are not;
// the bubble keeps its parts from the earlier of the kept tail's first step
// and its first tool call's step; the indicator goes on the path after the
// bubble, all in one transaction.
func TestPersistLiveCompaction(t *testing.T) {
	db, _, svc := setupB26(t)
	ctx := context.Background()
	thread(t, db, "t", "T", `{"activePath":["t--u1","t--old","t--done","t--u2","t--ind","t--b"]}`)
	for i, id := range []string{"u1", "old", "done", "off", "u2", "ind", "b"} {
		at := "2026-01-01T00:00:0" + strconv.Itoa(i+1) + ".000Z"
		message(t, db, "t--"+id, "t", "t--"+id, at, at)
	}
	exec(t, db, `UPDATE chat_messages SET metadata = '{"isCompactionIndicator":true}' WHERE id IN ('t--old', 't--ind')`)
	exec(t, db, `UPDATE chat_messages SET metadata = '{"isCompacted":true}' WHERE id = 't--done'`)
	exec(t, db, `UPDATE chat_messages SET metadata = '{"usage":{"inputTokens":3},"x":1}' WHERE id = 't--u2'`)
	exec(t, db, `UPDATE chat_messages SET message = '{"id":"b","role":"assistant","parts":[{"type":"step-start"},{"type":"text","text":"a"},{"type":"step-start"},{"type":"tool-x","toolCallId":"c1"},{"type":"step-start"},{"type":"text","text":"z"}]}' WHERE id = 't--b'`)
	meta := func(id string) string {
		var m string
		_ = db.QueryRow(`SELECT metadata FROM chat_messages WHERE id = ?`, id).Scan(&m)
		return m
	}
	var pushed []string
	push := func(_ context.Context, typ string, data any) error {
		pushed = append(pushed, typ)
		return nil
	}
	// The turn started at 00:00:05.5 (after "u2", before "ind").
	in := LiveCompaction{
		ThreadID: "t", BubbleID: "t--b",
		Live:            liveObj(t, `{"summary":"S","originalTokens":9000,"compactedTokens":1000,"compactedCount":3,"anchorToolCallId":"c1","keepFromStep":2}`),
		HistoryUIIDs:    []string{"u1", "done", "off", "u2"},
		TurnStartedAtMs: 1767225605500,
		Text:            func(n int) string { return "n=" + strconv.Itoa(n) },
	}
	if !svc.PersistLiveCompaction(ctx, in, push) {
		t.Fatal("not persisted")
	}
	for id, want := range map[string]string{
		"t--u1":   `{"isCompacted":true}`,
		"t--u2":   `{"usage":{"inputTokens":3},"x":1,"isCompacted":true}`,
		"t--ind":  `{"isCompactionIndicator":true,"isCompacted":true}`,
		"t--b":    `{"compactedPartsBefore":2}`,
		"t--old":  `{"isCompactionIndicator":true}`,
		"t--done": `{"isCompacted":true}`,
		"t--off":  `{}`,
	} {
		if got := meta(id); got != want {
			t.Errorf("%s: %s, want %s", id, got, want)
		}
	}
	var id, msg, m, parent string
	var depth int
	if err := db.QueryRow(`SELECT id, message, metadata, parent_id, depth FROM chat_messages WHERE id LIKE 't--compaction-%'`).Scan(&id, &msg, &m, &parent, &depth); err != nil {
		t.Fatal(err)
	}
	if want := `{"isCompactionIndicator":true,"compactedMessageCount":4,"compactedMessageIds":["t--u1","t--u2","t--ind","t--b"],"compactionSummary":"S","originalTokens":9000,"compactedTokens":1000,"liveTurnMessageId":"t--b"}`; m != want {
		t.Errorf("indicator metadata: %s", m)
	}
	if !strings.Contains(msg, `"role":"assistant","parts":[{"type":"text","text":"n=4"}]`) || parent != "t--b" || depth != 6 {
		t.Errorf("indicator: %s parent %s depth %d", msg, parent, depth)
	}
	var tm string
	_ = db.QueryRow(`SELECT metadata FROM chat_threads WHERE id = 't'`).Scan(&tm)
	if !strings.Contains(tm, `"t--b","`+id+`"]`) {
		t.Errorf("path: %s", tm)
	}
	// message_updated for each marked row, the bubble (tool parts) too.
	if got := strings.Join(pushed, ","); !strings.HasPrefix(got, "message_updated,message_updated,message_updated,message_updated") {
		t.Errorf("broadcasts: %s", got)
	}

	// Truncated: the flag, and a tail whose first step precedes its first
	// tool call keeps from that step.
	thread(t, db, "t4", "T", `{"activePath":["t4--b"]}`)
	message(t, db, "t4--b", "t4", "t4--b", "2026-01-01T00:00:09.000Z", "2026-01-01T00:00:09.000Z")
	exec(t, db, `UPDATE chat_messages SET message = '{"id":"b","role":"assistant","parts":[{"type":"step-start"},{"type":"text","text":"a"},{"type":"step-start"},{"type":"text","text":"b"},{"type":"step-start"},{"type":"tool-x","toolCallId":"c9"}]}' WHERE id = 't4--b'`)
	in4 := in
	in4.ThreadID, in4.BubbleID, in4.Truncated = "t4", "t4--b", true
	in4.Live = liveObj(t, `{"summary":"S","originalTokens":9000,"compactedTokens":1000,"anchorToolCallId":"c9","keepFromStep":1}`)
	if !svc.PersistLiveCompaction(ctx, in4, push) {
		t.Fatal("t4 not persisted")
	}
	if got := meta("t4--b"); got != `{"compactedPartsBefore":2}` {
		t.Errorf("t4 bubble: %s", got)
	}
	var m4 string
	_ = db.QueryRow(`SELECT metadata FROM chat_messages WHERE id LIKE 't4--compaction-%'`).Scan(&m4)
	if !strings.HasSuffix(m4, `"liveTurnMessageId":"t4--b","compactionTruncated":true}`) || !strings.Contains(m4, `"compactedMessageCount":1,`) {
		t.Errorf("t4 indicator: %s", m4)
	}

	// Nothing written: no anchor in the bubble and the step past its steps;
	// a lone surrogate in a row to mark (Node's to keep).
	count := func(thread string) int {
		var n int
		_ = db.QueryRow(`SELECT COUNT(*) FROM chat_messages WHERE thread_id = ? AND id LIKE '%compaction-%'`, thread).Scan(&n)
		return n
	}
	thread(t, db, "t2", "T", `{"activePath":["t2--u1","t2--b"]}`)
	message(t, db, "t2--u1", "t2", "t2--u1", ts, ts)
	message(t, db, "t2--b", "t2", "t2--b", ts, ts)
	exec(t, db, `UPDATE chat_messages SET message = '{"id":"b","role":"assistant","parts":[{"type":"text","text":"a"}]}' WHERE id = 't2--b'`)
	in2 := in
	in2.ThreadID, in2.BubbleID, in2.HistoryUIIDs = "t2", "t2--b", []string{"u1"}
	in2.Live = liveObj(t, `{"summary":"S","originalTokens":9000,"compactedTokens":1000,"anchorToolCallId":"zz","keepFromStep":0}`)
	if svc.PersistLiveCompaction(ctx, in2, push) || count("t2") != 0 || meta("t2--u1") != `{}` {
		t.Errorf("no anchor wrote: %d %s", count("t2"), meta("t2--u1"))
	}
	// A stopped turn's thread that went on already: nothing.
	thread(t, db, "t5", "T", `{"activePath":["t5--u1","t5--b","t5--u2"]}`)
	for _, id := range []string{"u1", "b", "u2"} {
		message(t, db, "t5--"+id, "t5", "t5--"+id, ts, ts)
	}
	exec(t, db, `UPDATE chat_messages SET message = '{"id":"b","role":"assistant","parts":[{"type":"step-start"},{"type":"tool-x","toolCallId":"c1"}]}' WHERE id = 't5--b'`)
	in5 := in
	in5.ThreadID, in5.BubbleID, in5.HistoryUIIDs, in5.OnlyIfLast = "t5", "t5--b", []string{"u1"}, true
	in5.Live = liveObj(t, `{"summary":"S","originalTokens":9000,"compactedTokens":1000,"anchorToolCallId":"c1","keepFromStep":0}`)
	if svc.PersistLiveCompaction(ctx, in5, push) || count("t5") != 0 || meta("t5--u1") != `{}` {
		t.Errorf("a thread that went on: %d %s", count("t5"), meta("t5--u1"))
	}
	exec(t, db, `UPDATE chat_threads SET metadata = '{"activePath":["t5--u1","t5--b"]}' WHERE id = 't5'`)
	if !svc.PersistLiveCompaction(ctx, in5, push) || count("t5") != 1 || meta("t5--u1") != `{"isCompacted":true}` || meta("t5--b") != `{}` {
		t.Errorf("a stopped turn's: %d %s %s", count("t5"), meta("t5--u1"), meta("t5--b"))
	}

	thread(t, db, "t3", "T", `{"activePath":["t3--u1","t3--b"]}`)
	message(t, db, "t3--u1", "t3", "t3--u1", ts, ts)
	message(t, db, "t3--b", "t3", "t3--b", ts, ts)
	exec(t, db, `UPDATE chat_messages SET metadata = '{"x":"\ud800"}' WHERE id = 't3--u1'`)
	exec(t, db, `UPDATE chat_messages SET message = '{"id":"b","role":"assistant","parts":[{"type":"step-start"},{"type":"text","text":"a"}]}' WHERE id = 't3--b'`)
	in3 := in
	in3.ThreadID, in3.BubbleID, in3.HistoryUIIDs = "t3", "t3--b", []string{"u1"}
	in3.Live = liveObj(t, `{"summary":"S","originalTokens":9000,"compactedTokens":1000,"anchorToolCallId":null,"keepFromStep":0}`)
	if svc.PersistLiveCompaction(ctx, in3, push) || count("t3") != 0 || meta("t3--u1") != `{"x":"\ud800"}` {
		t.Errorf("surrogate wrote: %d %s", count("t3"), meta("t3--u1"))
	}
}

// A steered turn writes a bubble per steer. The kept tail may start in any
// of them: the turn's bubbles and steers before it are the summary's, the
// ones after it stay whole (postmortem/412).
func TestPersistLiveCompactionOfASteeredTurn(t *testing.T) {
	for name, c := range map[string]struct{ live, u1, a, s, b string }{
		"kept from the last bubble": {`"anchorToolCallId":"c3","keepFromStep":3`,
			`{"isCompacted":true}`, `{"isCompacted":true}`, `{"isCompacted":true}`, `{"compactedPartsBefore":2}`},
		"kept from the first bubble, compacted before the steer": {`"anchorToolCallId":"c2","keepFromStep":1`,
			`{"isCompacted":true}`, `{"compactedPartsBefore":2}`, `{}`, `{}`},
		"no tool call in the tail: by the turn's steps": {`"anchorToolCallId":null,"keepFromStep":3`,
			`{"isCompacted":true}`, `{"isCompacted":true}`, `{"isCompacted":true}`, `{"compactedPartsBefore":2}`},
		"kept from the last bubble's start": {`"anchorToolCallId":null,"keepFromStep":2`,
			`{"isCompacted":true}`, `{"isCompacted":true}`, `{"isCompacted":true}`, `{}`},
	} {
		t.Run(name, func(t *testing.T) {
			db, _, svc := setupB26(t)
			thread(t, db, "t", "T", `{"activePath":["t--u1","t--a","t--s","t--b"]}`)
			for i, id := range []string{"u1", "a", "s", "b"} {
				at := "2026-01-01T00:00:0" + strconv.Itoa(i+1) + ".000Z"
				message(t, db, "t--"+id, "t", "t--"+id, at, at)
			}
			exec(t, db, `UPDATE chat_messages SET message = '{"id":"a","role":"assistant","parts":[{"type":"step-start"},{"type":"tool-x","toolCallId":"c1"},{"type":"step-start"},{"type":"tool-x","toolCallId":"c2"}]}' WHERE id = 't--a'`)
			exec(t, db, `UPDATE chat_messages SET message = '{"id":"b","role":"assistant","parts":[{"type":"step-start"},{"type":"text","text":"x"},{"type":"step-start"},{"type":"tool-x","toolCallId":"c3"}]}' WHERE id = 't--b'`)
			in := LiveCompaction{ThreadID: "t", BubbleID: "t--b", EarlierBubbleIDs: []string{"t--gone", "t--a"},
				Live:         liveObj(t, `{"summary":"S","originalTokens":9000,"compactedTokens":1000,`+c.live+`}`),
				HistoryUIIDs: []string{"u1"}, TurnStartedAtMs: 1767225601500,
				Text: func(n int) string { return strconv.Itoa(n) }}
			if !svc.PersistLiveCompaction(context.Background(), in, nil) {
				t.Fatal("not persisted")
			}
			for id, want := range map[string]string{"u1": c.u1, "a": c.a, "s": c.s, "b": c.b} {
				var m string
				_ = db.QueryRow(`SELECT metadata FROM chat_messages WHERE id = ?`, "t--"+id).Scan(&m)
				if m != want {
					t.Errorf("%s: %s, want %s", id, m, want)
				}
			}
			var ind string
			_ = db.QueryRow(`SELECT metadata FROM chat_messages WHERE id LIKE 't--compaction-%'`).Scan(&ind)
			if !strings.Contains(ind, `"liveTurnMessageId":"t--b"`) {
				t.Errorf("indicator: %s", ind)
			}
		})
	}
}
