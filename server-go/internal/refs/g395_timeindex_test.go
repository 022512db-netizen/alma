package refs_test

import (
	"context"
	"database/sql"
	"errors"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/refs"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/schema"
	"github.com/yetone/alma/server-go/internal/store"
)

// G395: time-index reads, asks the tool model and writes in Go.
func TestG395TimeIndex(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chat_threads.db")
	if _, err := schema.Migrate(context.Background(), path); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	const at = "2031-07-02T04:00:00.000Z"
	exec(`INSERT INTO chat_threads (id, title, metadata, is_incognito, created_at, updated_at) VALUES ('t1','T','{"activePath":["m1","m2","m3"]}',0,?,?),('t2','T','{"activePath":["m4"]}',1,?,?),('t3','T','{}',0,?,?),('t4','T','{"activePath":["gone"]}',0,?,?)`, at, at, at, at, at, at, at, at)
	text := "I shipped the beta on 2031-07-01 and will finish docs by 2031-07-10."
	long := "Docs done 2031-07-01. " + strings.Repeat("x", 13000)
	msg := func(id, role, parts string) {
		exec(`INSERT INTO chat_messages (id, thread_id, slot_id, message, timestamp, metadata, created_at, updated_at) VALUES (?, 't1', ?, ?, ?, '{"sentAtTimeZone":"Asia/Shanghai"}', ?, ?)`,
			id, "slot-"+id, `{"id":"`+id+`","role":"`+role+`","parts":`+parts+`}`, at, at, at)
	}
	msg("m1", "user", `[{"type":"text","text":"`+text+`"}]`)
	msg("m2", "assistant", `[{"type":"text","text":"ok"}]`)
	msg("m3", "user", `[{"type":"file","url":"x"},{"type":"text","text":"`+long+`"}]`)

	reply, inGo := "", true
	var prompt string
	calls := 0
	type eff struct {
		inv  *string
		typ  string
		data any
	}
	var effects []eff
	s := &refs.Service{DB: func() *sql.DB { return db },
		Small: func(_ context.Context, system, p string) (string, bool, bool) {
			if !strings.HasPrefix(system, "Extract dated work claims") {
				return "[]", true, true // the time-clue reading
			}
			calls++
			prompt = p
			return reply, reply != "", inGo
		},
		Effect: func(inv *string, typ string, data any) error {
			effects = append(effects, eff{inv, typ, data})
			return nil
		}}
	g := router.New("")
	s.Register(g)
	post := func(body string) (int, string, error) {
		req := httptest.NewRequest("POST", "/api/refs/time-index", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		err := g.Lookup(req).Handler(w, req, []byte(body), false)
		return w.Code, strings.TrimSpace(w.Body.String()), err
	}

	reply = `[{"quote":"I shipped the beta on 2031-07-01","title":"Beta shipped","state":"completed","eventDate":"2031-07-01","dueDate":null,"completedDate":"2031-07-01"},` +
		`{"title":"Docs","quote":"will finish docs by 2031-07-10","state":"planned","eventDate":null,"dueDate":"2031-07-10","completedDate":null}]`
	facts := `[{"title":"Beta shipped","quote":"I shipped the beta on 2031-07-01","state":"completed","eventDate":"2031-07-01","dueDate":null,"completedDate":"2031-07-01"},` +
		`{"title":"Docs","quote":"will finish docs by 2031-07-10","state":"planned","eventDate":null,"dueDate":"2031-07-10","completedDate":null}]`
	want := func(cached string) string {
		return `{"messageId":"m1","sourceUri":"alma://thread/t1/message/slot-m1","originalSentAt":"` + at + `","originalTimeZone":"Asia/Shanghai","modelDerived":true,"cached":` + cached +
			`,"facts":` + facts + `,"nextChunkOffset":null,"nextOffset":1,"nonTextPartsExcluded":false}`
	}
	code, got, err := post(`{"threadId":"t1"}`)
	if err != nil || code != 200 || got != want("false") {
		t.Fatalf("index: %d %s %v", code, got, err)
	}
	if !strings.HasPrefix(prompt, `{"sentAt":"`+at+`","sentAtTimeZone":"Asia/Shanghai","sourceMessageId":"m1","originalText":"I shipped`) ||
		!strings.HasSuffix(prompt, `","chunkOffset":0,"textLength":68}`) {
		t.Errorf("prompt %s", prompt)
	}
	var chunks, rows int
	var stored string
	db.QueryRow(`SELECT count(*), max(facts) FROM temporal_message_chunks WHERE message_id='m1'`).Scan(&chunks, &stored)
	db.QueryRow(`SELECT count(*) FROM temporal_fact_rows WHERE message_id='m1' AND due_date='2031-07-10'`).Scan(&rows)
	if chunks != 1 || rows != 1 || stored != facts {
		t.Errorf("rows: %d chunks, %d facts, %s", chunks, rows, stored)
	}
	if len(effects) != 1 || effects[0].inv == nil || *effects[0].inv != "" || effects[0].typ != "time_clues_changed" {
		t.Errorf("effects %+v", effects)
	}

	// Cached: no model call.
	if _, got, _ := post(`{"threadId":"t1","offset":0}`); got != want("true") || calls != 1 {
		t.Errorf("cached: %s calls=%d", got, calls)
	}
	// An assistant row is skipped; the cache still drops.
	effects = nil
	if _, got, _ := post(`{"threadId":"t1","offset":1}`); got != `{"skipped":true,"nextOffset":2,"nextChunkOffset":null,"reason":"not-human-authored","facts":[]}` ||
		len(effects) != 1 || effects[0].typ != "" || effects[0].inv == nil {
		t.Errorf("skipped: %s %+v", got, effects)
	}
	// A long text with a file part: the first chunk, offset kept.
	reply = `[]`
	if _, got, _ := post(`{"threadId":"t1","offset":2}`); !strings.Contains(got, `"facts":[],"nextChunkOffset":12000,"nextOffset":2,"nonTextPartsExcluded":true}`) ||
		!strings.Contains(prompt, `"chunkOffset":0,"textLength":13022}`) || strings.Count(prompt, "x") != 12500-22+2 { // +2: the keys originalText, textLength
		t.Errorf("long: %s / %d", got, strings.Count(prompt, "x"))
	}

	// Thrown errors are 422 with their message.
	for _, c := range []struct{ body, reply, want string }{
		{`{"threadId":"t1","offset":3}`, "", "Message offset out of range"},
		{`{"threadId":"t2"}`, "", "Thread unavailable"},
		{`{"threadId":"nope"}`, "", "Thread unavailable"},
		{`{"threadId":"t3"}`, "", "Original selected path is incomplete; read and repair the source before indexing"},
		{`{"threadId":"t4"}`, "", "Original selected path is incomplete; read and repair the source before indexing"},
		{`{"threadId":"t1","offset":2,"chunkOffset":5}`, "", "Invalid original-text chunk offset"},
		{`{"threadId":"t1","offset":2,"chunkOffset":24000}`, "", "Invalid original-text chunk offset"},
		{`{"threadId":"t1","offset":2,"chunkOffset":12000}`, "", "Semantic extraction returned no result"},
		{`{"threadId":"t1","offset":2,"chunkOffset":12000}`, "not json", "Semantic extraction returned invalid JSON"},
		{`{"threadId":"t1","offset":2,"chunkOffset":12000}`, `[{"title":"a","quote":"x","state":"done","eventDate":null,"dueDate":null,"completedDate":null}]`, "Semantic extraction returned facts in an unexpected shape"},
		{`{"threadId":"t1","offset":2,"chunkOffset":12000}`, `[{"title":"a","quote":"x","state":"planned","eventDate":"2031-02-30","dueDate":null,"completedDate":null}]`, "Semantic extraction returned facts in an unexpected shape"},
		{`{"threadId":"t1","offset":2,"chunkOffset":12000}`, `[{"title":"a","quote":"x","state":"planned","eventDate":null,"dueDate":null}]`, "Semantic extraction returned facts in an unexpected shape"},
		{`{"threadId":"t1","offset":2,"chunkOffset":12000}`, `[{"title":"a","quote":"x","state":"planned","eventDate":null,"dueDate":null,"completedDate":"2031-07-01"}]`, "A promise/plan is not a completion"},
		{`{"threadId":"t1","offset":2,"chunkOffset":12000}`, `[{"title":"a","quote":"Docs done","state":"completed","eventDate":null,"dueDate":null,"completedDate":null}]`, "Semantic extraction quoted text that was not in the original source"},
	} {
		reply = c.reply
		if code, got, err := post(c.body); code != 422 || got != `{"error":"`+c.want+`"}` || err != nil {
			t.Errorf("%s %q: %d %s %v", c.body, c.reply, code, got, err)
		}
	}
	// The second chunk sees 500 units before it.
	reply = `[{"title":"a","quote":"xxx","state":"unconfirmed","eventDate":null,"dueDate":null,"completedDate":null}]`
	if code, got, _ := post(`{"threadId":"t1","offset":2,"chunkOffset":12000}`); code != 200 || !strings.Contains(got, `"nextChunkOffset":null,"nextOffset":null,`) {
		t.Errorf("second chunk: %d %s", code, got)
	}

	// A call Go does not make, the kill switch, no model: Node's.
	inGo, reply = false, "[]"
	db.Exec(`DELETE FROM temporal_message_chunks`)
	if _, _, err := post(`{"threadId":"t1"}`); !errors.Is(err, httpx.ErrDefer) || httpx.DeferWhy(err) != "time index model" {
		t.Errorf("not in Go: %v", err)
	}
	t.Setenv("ALMA_NODE_REFS_TIME_INDEX", "1")
	if _, _, err := post(`{"threadId":"t1"}`); !errors.Is(err, httpx.ErrDefer) {
		t.Errorf("kill switch: %v", err)
	}
}
