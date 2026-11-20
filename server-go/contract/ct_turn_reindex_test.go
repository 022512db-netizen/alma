//go:build contract

package contract

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// go-bridge(row-reindex): a Go turn's settle-time search reindex
// (reindexMessageSearchIndex: the row's FTS entry and its reference links) is
// written in Go (msgindex.Reindex) instead of Node's /turn/row "reindex".
// The FTS rows and reference_links read back from SQLite must match in node,
// go and go-proxy mode and with ALMA_NODE_ROW_REINDEX=1; the golden is
// recorded in node mode. The log proves who wrote: "reindex of R in Go" only
// for Go turns without the kill switch, never "deferred to Node" for these
// replies.

func rowReindexInGo() bool { return b24Turns() && os.Getenv("ALMA_NODE_ROW_REINDEX") != "1" }

func TestCtTurnRowReindex(t *testing.T) {
	c, llm, model, ws, r := b28Setup(t)
	db := ctDB(t)
	from := b25LogLen(t)
	replies := []struct{ tag, reply string }{
		{"ct-rri-plain", "plain reply about the weather"},
		{"ct-rri-cjk", "我们今天讨论了自然语言处理的分词问题 and some English"},
		{"ct-rri-link", "see @[the plan](alma://project/ct-rri-proj) and @[other](alma://thread/ct-rri-other)"},
	}
	var rowIDs []string
	for _, x := range replies {
		tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
		r.n.add(tid)
		llm.On(tfStream(x.tag), mockllm.Reply{Text: x.reply})
		// route: WS /ws/threads
		mark := generate(t, ws, tid, model, x.tag+" go")
		ws.waitFor(mark, 60*time.Second, "turn completed", func(m map[string]any) bool {
			return m["type"] == "generation_completed" && dig(m, "data", "threadId") == tid
		})
		tfIdle(t, c, tid)
		var id, slot string
		eventually(t, 15*time.Second, "assistant row", func() bool {
			return db.QueryRow(`SELECT id, coalesce(slot_id, '') FROM chat_messages WHERE thread_id = ? AND json_extract(message, '$.role') = 'assistant'`, tid).Scan(&id, &slot) == nil
		})
		r.n.add(id)
		r.n.add(slot)
		rowIDs = append(rowIDs, id)
		eventually(t, 15*time.Second, "assistant FTS", func() bool { return turnRowFTS(t, db, id) != "" })
		r.line(x.tag)
		r.line("  fts " + r.n.str(turnRowFTS(t, db, id)))
		rows, err := db.Query(`SELECT from_uri, to_uri, to_kind, coalesce(label, '-'), thread_id, slot_id, role, source FROM reference_links WHERE message_id = ? ORDER BY to_uri`, id)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var f [8]string
			if err := rows.Scan(&f[0], &f[1], &f[2], &f[3], &f[4], &f[5], &f[6], &f[7]); err != nil {
				t.Fatal(err)
			}
			r.line("  link " + r.n.str(strings.Join(f[:], " ")))
		}
		rows.Close()
		var hits int
		q := "weather"
		if x.tag == "ct-rri-cjk" {
			q = "分词"
		} else if x.tag == "ct-rri-link" {
			q = "plan"
		}
		if err := db.QueryRow(`SELECT count(*) FROM messages_fts WHERE messages_fts MATCH ? AND message_id = ?`, q, id).Scan(&hits); err != nil {
			t.Fatal(err)
		}
		r.line("  match " + q + " " + itoa(hits))
	}
	if b24HasLog(t) {
		inGo, deferred := 0, b27Count(t, from, " reindex of ", " deferred to Node")
		for _, id := range rowIDs {
			inGo += b27Count(t, from, " reindex of "+id+" in Go")
		}
		if rowReindexInGo() {
			if inGo < len(rowIDs) || deferred != 0 {
				t.Errorf("reindexes in Go %d (want ≥ %d), deferred to Node %d", inGo, len(rowIDs), deferred)
			}
		} else if inGo != 0 || deferred != 0 {
			t.Errorf("mode %s (Node reindexes): %d in Go, %d deferred", ctServer(), inGo, deferred)
		}
	}
	goldenCompare(t, "turn-row-reindex.golden.txt", r.lines)
	b28Clean(t)
}
