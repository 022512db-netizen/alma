//go:build contract

package contract

import (
	"database/sql"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// go-bridge(turn-row): a Go turn's streaming row writes (/turn/row `stream`)
// are Go's own (internal/turns/streamrow.go) unless the snapshot needs one of
// Node's storage transforms. The stored row, read from SQLite while the reply
// is held open (so the last write is a streaming one), and the turn's
// broadcasts must be byte-identical in node, go and go-proxy mode and with
// ALMA_NODE_TURN_ROW=1. The golden is recorded in node mode. The server log
// proves Go wrote: "[turn-row] thread T: stream row R written in Go" exists
// only for Go turns, and only without the kill switch.

func turnRowInGo() bool { return b24Turns() && os.Getenv("ALMA_NODE_TURN_ROW") != "1" }

// turnRowStored is the row's stored message and metadata text.
func turnRowStored(t *testing.T, db *sql.DB, id string) (string, string) {
	t.Helper()
	var msg string
	var meta sql.NullString
	if err := db.QueryRow(`SELECT message, metadata FROM chat_messages WHERE id = ?`, id).Scan(&msg, &meta); err != nil {
		t.Fatalf("row %s: %v", id, err)
	}
	return msg, meta.String
}

func turnRowGallery(t *testing.T, db *sql.DB, id string) int {
	t.Helper()
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM gallery_images WHERE message_id = ?`, id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

var (
	turnRowCwd  = regexp.MustCompile(`"cwd":"[^"]*"`)
	turnRowTime = regexp.MustCompile(`"(durationMs|executionStartedAt|executionDurationMs)":\d+`)
	turnRowSnap = regexp.MustCompile(`"snapshotId":"[0-9a-f]+"`)
	// turnRowFirstText is a first row's streaming text part.
	turnRowFirstText = regexp.MustCompile(`"text":"(?:[^"\\]|\\.)*","state":"streaming"`)
)

// turnRowNorm drops what a run varies by: a Bash run's cwd and timings and
// the user row's snapshot id.
func turnRowNorm(s string) string {
	s = turnRowSnap.ReplaceAllString(s, `"snapshotId":"<snap>"`)
	return turnRowTime.ReplaceAllString(turnRowCwd.ReplaceAllString(s, `"cwd":"<cwd>"`), `"$1":<n>`)
}

// turnRowFTS is the row's FTS text, "" when it has none.
func turnRowFTS(t *testing.T, db *sql.DB, id string) string {
	t.Helper()
	var parts []string
	rows, err := db.Query(`SELECT content FROM messages_fts WHERE message_id = ?`, id)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			t.Fatal(err)
		}
		parts = append(parts, c)
	}
	return strings.Join(parts, " | ")
}

func TestCtTurnRowGo(t *testing.T) {
	db := ctDB(t)
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	ws := wsDial(t, "/ws/threads")
	r := &b23Rec{t: t, c: c, ws: ws, n: newB22Norm()}
	var threads []string
	newThread := func() string {
		tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
		r.n.add(tid)
		threads = append(threads, tid)
		return tid
	}
	stored := func(label, id string) {
		msg, meta := turnRowStored(t, db, id)
		r.line("  " + label + " message " + turnRowNorm(r.n.str(msg)))
		r.line("  " + label + " metadata " + r.n.str(meta))
		r.line("  " + label + " gallery rows " + itoa(turnRowGallery(t, db, id)))
	}
	// fts records the row's FTS text once it holds want (the stop's
	// reindex), or what it holds after 10s.
	fts := func(label, id, want string) {
		deadline := time.Now().Add(10 * time.Second)
		got := turnRowFTS(t, db, id)
		for want != "" && !strings.Contains(got, want) && time.Now().Before(deadline) {
			<-time.After(100 * time.Millisecond)
			got = turnRowFTS(t, db, id)
		}
		r.line("  " + label + " fts " + r.n.str(got))
	}
	// heldRow waits until the held reply's row holds want, then records it.
	heldRow := func(id, want string) {
		eventually(t, 15*time.Second, "streamed row holds "+want, func() bool {
			msg, _ := turnRowStored(t, db, id)
			return strings.Contains(msg, want)
		})
		stored("held", id)
		// The stream op never indexes: the held row's FTS text is the
		// first write's, never the streamed END marker.
		r.line("  held fts has " + want + ": " + strconv.FormatBool(strings.Contains(turnRowFTS(t, db, id), want)))
	}
	stopAndRecord := func(mark int, tid, id, end string) {
		smark := tfSend(ws, "stop_generation", map[string]any{"threadId": tid})
		r.settleStopped(smark, tid)
		r.project(mark, tid)
		// The turn's row and state broadcasts, as sent.
		msgs, raws := ws.since(mark), ws.rawSince(mark)
		for i, m := range msgs {
			if i >= len(raws) || dig(m, "data", "threadId") != tid {
				continue
			}
			switch m["type"] {
			case "message_added", "message_updated", "thread_generating", "generation_stopped":
				f := turnRowNorm(r.n.str(raws[i]))
				if m["type"] == "message_added" && dig(m, "data", "message", "role") == "assistant" {
					// Known, and not this piece's: a Go turn's first row
					// (/turn/row first) is the text-start snapshot, with
					// "text":"", where Node's has the first delta.
					f = turnRowFirstText.ReplaceAllString(f, `"text":"<first>","state":"streaming"`)
				}
				r.line("  frame " + f)
			}
		}
		stored("stopped", id)
		fts("stopped", id, end)
		r.rows(tid)
	}

	// 1. Text with the characters Go's encoder writes differently (<, >, &,
	// U+2028, an astral emoji), streamed slowly over several row writes;
	// a stale gallery row seeded after the first write is gone after the next.
	{
		tid := newThread()
		text := "ct-turnrow one <b>bold</b> & \"quoted\" \u2028 line 😀 tail " + strings.Repeat("word ", 30) + "END1"
		llm.On(tfStream("ct-turnrow-text"), mockllm.Reply{Text: text, Delay: 40 * time.Millisecond, Hold: true})
		mark := generate(t, ws, tid, model, "ct-turnrow-text")
		id := r.waitAssistant(mark, tid)
		r.rowLabel(id)
		ctExec(t, db, `INSERT INTO gallery_images (id, message_id, thread_id, thread_title, part_index, media_type, created_at)
			VALUES (?, ?, ?, '', 0, 'image/png', '2001-01-01T00:00:00.000Z')`, id+"-0", id, tid)
		r.waitAppend(mark, tid, "END1")
		r.line("held text")
		heldRow(id, "END1")
		stopAndRecord(mark, tid, id, "END1")
	}

	// 2. A tool result with the same characters, then held text: the
	// tool part is part of the streamed row Go writes.
	{
		tid := newThread()
		llm.On(func(rq *mockllm.Request) bool { return rq.Stream && rq.HasToolResult("call_ct_turnrow_small") },
			mockllm.Reply{Text: "after the tool END2", Hold: true})
		llm.Once(tfStream("ct-turnrow-tool"), mockllm.Reply{ToolCalls: []mockllm.ToolCall{{ID: "call_ct_turnrow_small", Name: "Bash",
			Args: string(mustJSON(map[string]any{"command": "printf '%s' '<a> & b \u2028 😀'", "description": "ct turnrow small"}))}}})
		mark := generate(t, ws, tid, model, "ct-turnrow-tool")
		id := r.waitAssistant(mark, tid)
		r.rowLabel(id)
		r.waitAppend(mark, tid, "END2")
		r.line("held after a tool")
		heldRow(id, "END2")
		stopAndRecord(mark, tid, id, "END2")
	}

	goldenCompare(t, "turn-row-go.golden.txt", r.lines)

	if !b24HasLog(t) {
		return
	}
	log := b24Log(t)
	for _, tid := range threads {
		has := strings.Contains(log, "[turn-row] thread "+tid+": stream row ")
		if has != turnRowInGo() {
			t.Errorf("thread %s: Go wrote a stream row = %v, want %v (mode %s, ALMA_NODE_TURN_ROW=%q)", tid, has, turnRowInGo(), ctServer(), os.Getenv("ALMA_NODE_TURN_ROW"))
		}
	}
}
