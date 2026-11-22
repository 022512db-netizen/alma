//go:build contract

package contract

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"regexp"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// G5c-3: finalizeTurn's memory extraction — Node's own run in node mode and
// with the kill switch; Go's (internal/memories AfterTurn, run by
// internal/afterturn) after the finish for a Go turn. Two turns of one
// thread: the first adds a permanent, a temporary and a third memory (no
// candidates, so no dedup request) and keeps the temporary one; the second
// deletes one by judgment, skips a duplicate, adds one past a dedup "no",
// and cleans the temporary one up. The golden keeps every memory request
// (whole body), the message_updated metadata and the stored rows.

// memVec scripts the embeddings: one axis per keyword, a small distinct
// tail so no two scores tie, and the conversation text (the cleanup search)
// near all of them. Every value is a dyadic fraction float32 holds exactly.
func memVec(text string, dims int) []float64 {
	v := make([]float64, dims)
	switch {
	case strings.Contains(text, "\n\nassistant: "):
		v[0], v[1], v[2], v[7] = 0.5, 0.5, 0.5, 0.125
	case strings.Contains(text, "JOB"):
		v[2], v[7] = 1, 0.375
	case strings.Contains(text, "MEETING"):
		v[1], v[7] = 1, 0.25
	case strings.Contains(text, "CAT"):
		v[0], v[3] = 0.5, 0.75
	case strings.Contains(text, "TEA"):
		v[0], v[7] = 1, 0.125
	default:
		return mockllm.Embedding(text, dims)
	}
	return v
}

var memReqMarkers = [][]byte{
	[]byte("Extract memories from this conversation"),
	[]byte("The user wants to delete memories about"),
	[]byte("Is the new memory essentially a duplicate"),
	[]byte("You are a memory cleanup assistant"),
}

func isMemoryReq(r *mockllm.Request) bool {
	for _, m := range memReqMarkers {
		if bytes.Contains(r.Body, m) {
			return true
		}
	}
	return false
}

// memLocal is a local date and toLocaleTimeString() (the cleanup prompt).
// memWeekday is the sent-at line's weekday after a <local> time.
var memWeekday = regexp.MustCompile(`<local> (?:Mon|Tue|Wed|Thu|Fri|Sat|Sun) \(`)

var memAccess = regexp.MustCompile(`"accessCount":\d+`)

var memLocal = regexp.MustCompile(`\d{4}-\d{2}-\d{2} \d{1,2}:\d{2}:\d{2}(?:(?: |\x{202f})[AP]M)?`)

func TestCtAfterTurnMemoryG5(t *testing.T) {
	c := newClient(t)
	db := ctDB(t)
	llm := ctLLM(t)
	llm.SetEmbeddingFunc(memVec)
	model := b5Provider(t, c, llm, "openai", nil, nil)
	_, embModel := ctProvider(t, c, llm, "custom")
	mcToolModel(t, c, model)
	// No memory of another test may reach a search here, and none of this
	// test's may outlive it (TestCtTurnAnalyses retrieves any memory).
	c.del("/api/memories")
	t.Cleanup(func() { c.del("/api/memories") })
	ctPatchSettingsUndo(t, c, map[string]any{"memory": map[string]any{"enabled": true, "autoSummarize": true, "embeddingModel": embModel}})
	ws := wsDial(t, "/ws/threads")

	tag := uniq("ct-g5m")
	var phase atomic.Value
	phase.Store("")
	t.Cleanup(func() { phase.Store("") })
	in := func(p string) func(*mockllm.Request) bool {
		return func(r *mockllm.Request) bool { return phase.Load() == p && bytes.Contains(r.Body, []byte(tag)) }
	}
	has := func(r *mockllm.Request, s string) bool { return bytes.Contains(r.Body, []byte(s)) }
	on := func(p, marker string, reply string) {
		llm.On(func(r *mockllm.Request) bool { return in(p)(r) && has(r, marker) }, mockllm.Reply{Text: reply})
	}
	tid := str(ctThread(t, c, map[string]any{"model": model, "title": "fixed " + tag})["id"])
	llm.On(func(r *mockllm.Request) bool { return (in("1")(r) || in("2")(r)) && isSuggestionsReq(tag)(r) }, mockllm.Reply{Text: `{"suggestions": []}`})
	for _, p := range []string{"1", "2"} {
		p := p
		llm.On(func(r *mockllm.Request) bool {
			return in(p)(r) && !isMemoryReq(r) && !isSuggestionsReq(tag)(r) && !isTitleReq(tag)(r)
		}, mockllm.Reply{Text: "Noted, turn " + p + " " + tag})
	}

	// Turn 1: three adds; the cleanup keeps the temporary memory.
	on("1", "Extract memories from this conversation", "```json\n["+
		`{"operation": "add", "content": "User likes TEA `+tag+`", "durability": "permanent"},`+
		`{"operation": "add", "content": "User has a MEETING on Friday `+tag+`", "durability": "temporary"},`+
		`{"operation": "add", "content": "  User works a JOB at a bakery `+tag+`  "}`+
		"]\n```")
	on("1", "You are a memory cleanup assistant", "Keep everything: []")

	var lines []string
	var seen int
	labels := map[string]string{}
	norm := func(s string) string {
		ids := make([]string, 0, len(labels))
		for id := range labels {
			ids = append(ids, id)
		}
		sort.Slice(ids, func(i, j int) bool { return len(ids[i]) > len(ids[j]) })
		for _, id := range ids {
			s = strings.ReplaceAll(s, id, labels[id])
		}
		s = strings.ReplaceAll(strings.ReplaceAll(s, tag, "TAG"), tid, "TID")
		s = memLocal.ReplaceAllString(b22TS.ReplaceAllString(s, "<ts>"), "<local>")
		s = memWeekday.ReplaceAllString(s, "<local> <dow> (")
		// A memory's accessCount moves with retrievals that race the step
		// (the next turn's search), in Node as in Go.
		s = memAccess.ReplaceAllString(s, `"accessCount":<n>`)
		// The auto-selected skills' ids hash the bundled skills' paths on
		// the machine that ran the turn (c8Skills).
		s = c8Skills.ReplaceAllString(s, `"autoSelectedSkills":<ids>`)
		return g5cSlot.ReplaceAllString(s, `"slotId":"<slot>"`)
	}
	relabel := func() {
		rows, err := db.Query(`SELECT id, json_extract(message, '$.role'), coalesce(json_extract(message, '$.id'), '') FROM chat_messages WHERE thread_id = ? ORDER BY timestamp`, tid)
		if err != nil {
			t.Fatal(err)
		}
		n := map[string]int{}
		for rows.Next() {
			var id, role, msgID string
			if err := rows.Scan(&id, &role, &msgID); err != nil {
				t.Fatal(err)
			}
			n[role]++
			if _, ok := labels[id]; !ok {
				labels[id] = strings.ToUpper(role[:1]) + itoa(n[role])
			}
			// message.id (the originAnchors' messageId) is the row id's tail.
			if _, ok := labels[msgID]; !ok && msgID != "" && msgID != id {
				labels[msgID] = "msg-" + labels[id]
			}
		}
		rows.Close()
		mrows, err := db.Query(`SELECT id, content FROM memories`)
		if err != nil {
			t.Fatal(err)
		}
		for mrows.Next() {
			var id, content string
			if err := mrows.Scan(&id, &content); err != nil {
				t.Fatal(err)
			}
			for _, k := range []string{"JOB", "MEETING", "CAT", "TEA"} {
				if strings.Contains(content, k) {
					if _, ok := labels[id]; !ok {
						labels[id] = "<mem-" + k + ">"
					}
					break
				}
			}
		}
		mrows.Close()
	}
	turn := func(name, text string) {
		phase.Store(name)
		from := b25LogLen(t)
		mark := ws.mark()
		titleTurn(t, c, ws, model, tid, text)
		frame := ws.waitFor(mark, 60*time.Second, "message_updated with memoryExtracted", func(m map[string]any) bool {
			return m["type"] == "message_updated" && dig(m, "data", "threadId") == tid && dig(m, "data", "metadata", "memoryExtracted") == true
		})
		relabel()
		var reqs []mockllm.Request
		for _, r := range llm.Requests()[seen:] {
			if isMemoryReq(&r) {
				reqs = append(reqs, r)
			}
		}
		seen = len(llm.Requests())
		lines = append(lines, "turn "+name+" requests: "+itoa(len(reqs)))
		for _, r := range reqs {
			lines = append(lines, "turn "+name+" request: "+r.Method+" "+r.Path+" "+norm(string(r.Body)))
		}
		b, _ := json.Marshal(g5cMeta(dig(frame, "data", "metadata")))
		lines = append(lines, "turn "+name+" message_updated "+norm(str(dig(frame, "data", "id")))+": "+norm(string(b)))
		rows, err := db.Query(`SELECT content, metadata, thread_id, message_id, user_id FROM memories ORDER BY content`)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var content, meta string
			var thread, msg, user sql.NullString
			if err := rows.Scan(&content, &meta, &thread, &msg, &user); err != nil {
				t.Fatal(err)
			}
			lines = append(lines, "turn "+name+" memory: "+norm(content+" | "+meta+" | "+thread.String+" | "+msg.String+" | "+user.String))
		}
		rows.Close()
		if b24HasLog(t) {
			want := 0
			if g5cAfterTurnInGo() {
				want = 1
			}
			if k := b27Count(t, from, "[turn-finish] thread "+tid+": ", "memory, suggestions, endResources, skill run in Go"); k != want {
				t.Errorf("turn %s: %d memory run(s) in Go, want %d", name, k, want)
			}
			if k := b27Count(t, from, "memory to Node ("); k != 0 {
				t.Errorf("turn %s: %d memory run(s) fell back to Node", name, k)
			}
			if k := b27Count(t, from, "written by Node"); k != 0 {
				t.Errorf("turn %s: %d write(s) fell back to Node", name, k)
			}
		}
	}
	turn("1", "I like TEA, I work a JOB at a bakery, and I have a MEETING on Friday "+tag)

	// Turn 2: the cleanup names the temporary memory by id.
	var meetingID string
	for id, l := range labels {
		if l == "<mem-MEETING>" {
			meetingID = id
		}
	}
	if meetingID == "" {
		t.Fatalf("turn 1 stored no MEETING memory; lines:\n%s", strings.Join(lines, "\n"))
	}
	on("2", "Extract memories from this conversation", `Sure: [`+
		`{"operation": "delete", "content": "User's JOB `+tag+`"},`+
		`{"operation": "add", "content": "User really likes TEA `+tag+`", "durability": "permanent"},`+
		`{"operation": "add", "content": "User has a CAT named Miso `+tag+`", "durability": "permanent"}`+
		`]`)
	on("2", "The user wants to delete memories about", "Delete [1]")
	llm.On(func(r *mockllm.Request) bool {
		return in("2")(r) && has(r, "Is the new memory essentially a duplicate") && has(r, `New memory to add: \"User really likes TEA`)
	}, mockllm.Reply{Text: `{"isDuplicate": true, "reason": "same", "duplicateOf": 1}`})
	on("2", "Is the new memory essentially a duplicate", `{"isDuplicate": false}`)
	on("2", "You are a memory cleanup assistant", `["`+meetingID+`", "not-a-candidate"]`)
	turn("2", "I quit that JOB, the MEETING is over, and my CAT Miso says hi "+tag)

	goldenCompare(t, "afterturn-memory-g5.golden.txt", lines)
}
