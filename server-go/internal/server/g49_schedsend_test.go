package server

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/nodechild"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

const g49Schema = `
CREATE TABLE workspaces (id TEXT PRIMARY KEY, name TEXT, path TEXT, is_temporary INTEGER NOT NULL DEFAULT 0, project_config TEXT);
CREATE TABLE chat_threads (id TEXT PRIMARY KEY NOT NULL, title TEXT NOT NULL, model TEXT, tools TEXT, tools_compact_view INTEGER,
 prompt_app_id TEXT, workspace_id TEXT, artifact_workspace_id TEXT,
 is_generating INTEGER DEFAULT 0, is_favorited INTEGER DEFAULT 0, is_favorite_pinned INTEGER DEFAULT 0, favorite_pinned_order INTEGER,
 sidebar_pin_slot INTEGER, is_incognito INTEGER DEFAULT 0, enable_artifacts INTEGER DEFAULT 0, parent_thread_id TEXT,
 reasoning_effort TEXT DEFAULT 'medium', fast_mode INTEGER, skill_ids TEXT, metadata TEXT DEFAULT '{}', created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE TABLE chat_messages (id TEXT PRIMARY KEY NOT NULL, thread_id TEXT NOT NULL, parent_id TEXT, slot_id TEXT,
 depth INTEGER NOT NULL DEFAULT 0, parent_tool_call_id TEXT, message TEXT NOT NULL, timestamp TEXT NOT NULL, metadata TEXT DEFAULT '{}',
 created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
INSERT INTO chat_threads (id, title, model, metadata, created_at, updated_at) VALUES
 ('t1', 'One', 'openai:gpt', '{"note":1}', '2026-01-01T00:00:00.000Z', '2026-01-01T00:00:00.000Z'),
 ('t2', 'Two', NULL, '{}', '2026-01-01T00:00:00.000Z', '2026-01-01T00:00:00.000Z');
`

func TestG49CreateScheduledSend(t *testing.T) {
	const now = 1_800_000_000_000.0
	obj := func(s string) *jsonx.Object {
		t.Helper()
		v, err := jsonx.Parse([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		o, _ := jsonx.AsObject(v)
		return o
	}
	for _, c := range []struct {
		body  string
		err   string
		known bool
		text  string
		at    float64
	}{
		{`{}`, "text is required", true, "", 0},
		{`{"text":"  　 "}`, "text is required", true, "", 0},
		{`{"text":" 继续 ","at":1800000060000.4}`, "", true, "继续", 1800000060000},
		{`{"text":"x","at":1800000060000.5}`, "", true, "x", 1800000060001},
		{`{"text":"x","at":5}`, "", true, "x", now}, // past: now
		{`{"text":"x","at":0}`, "at must be a time (ms epoch or ISO 8601)", true, "", 0},
		{`{"text":"x","at":-1}`, "at must be a time (ms epoch or ISO 8601)", true, "", 0},
		{`{"text":"x"}`, "at must be a time (ms epoch or ISO 8601)", true, "", 0},
		{`{"text":"x","at":null}`, "at must be a time (ms epoch or ISO 8601)", true, "", 0},
		{`{"text":"x","at":"  "}`, "at must be a time (ms epoch or ISO 8601)", true, "", 0},
		{`{"text":"x","at":" 1800000060000 "}`, "", true, "x", 1800000060000},
		{`{"text":"x","at":"2027-01-15T08:00:00.000Z"}`, "", true, "x", 1800000000000 + 0}, // replaced below
		{`{"text":"x","at":"2027-01-15T16:00:00+08:00"}`, "", true, "x", 0},
		{`{"text":"x","at":"2027-01-15"}`, "", false, "", 0},
		{`{"text":"x","at":"0x10"}`, "", false, "", 0},
		{`{"text":"x","at":"tomorrow"}`, "", false, "", 0},
		{`{"text":"x","at":1802592000001}`, "at is more than 30 days ahead", true, "", 0},
		{`{"text":"x","at":1802592000000}`, "", true, "x", 1802592000000},
		{`{"text":true,"at":1800000060000}`, "", true, "true", 1800000060000},
		{`{"text":12,"at":1800000060000}`, "", true, "12", 1800000060000},
		{`{"text":{"a":1},"at":1800000060000}`, "", false, "", 0},
		{`{"text":"` + strings.Repeat("😀", 2000) + `","at":1800000060000}`, "", true, strings.Repeat("😀", 2000), 1800000060000},
		{`{"text":"` + strings.Repeat("😀", 2000) + `x","at":1800000060000}`, "text is longer than 4000 characters", true, "", 0},
	} {
		send, msg, known := schedCreate(obj(c.body), now)
		if known != c.known || msg != c.err {
			t.Errorf("%.60s: %q %v, want %q %v", c.body, msg, known, c.err, c.known)
			continue
		}
		if !known || msg != "" {
			continue
		}
		want := c.at
		if strings.Contains(c.body, "2027-01-15") {
			want = float64(time.Date(2027, 1, 15, 8, 0, 0, 0, time.UTC).UnixMilli())
		}
		if send.text != c.text || send.at != want || send.createdAt != now {
			t.Errorf("%.60s: %+v, want %q at %v", c.body, send, c.text, want)
		}
	}
}

func TestG49ReadAndNextDelay(t *testing.T) {
	read := func(s string) (schedSend, bool) {
		v, err := jsonx.Parse([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		return readSchedSend(v)
	}
	for _, bad := range []string{`null`, `[]`, `{}`, `{"scheduledSend":null}`, `{"scheduledSend":{"text":" ","at":1}}`,
		`{"scheduledSend":{"text":"x","at":"1"}}`, `{"scheduledSend":{"text":1,"at":1}}`, `{"scheduledSend":[1]}`} {
		if _, ok := read(bad); ok {
			t.Errorf("%s: read", bad)
		}
	}
	if s, ok := read(`{"scheduledSend":{"text":" x ","at":7}}`); !ok || s.text != " x " || s.at != 7 || s.createdAt != 7 {
		t.Errorf("no createdAt: %+v %v", s, ok)
	}
	if s, ok := read(`{"scheduledSend":{"text":"x","at":7,"createdAt":3}}`); !ok || s.createdAt != 3 {
		t.Errorf("createdAt: %+v %v", s, ok)
	}

	if _, ok := schedNextDelay(nil, 0, true); ok {
		t.Error("none: armed")
	}
	sends := []schedSend{{at: 50_000}, {at: 10_500}}
	for _, c := range []struct {
		now     float64
		holding bool
		want    time.Duration
	}{
		{10_000, false, time.Second},
		{0, false, 10500 * time.Millisecond},
		{0, true, 3 * time.Second},
		{-100_000, false, time.Minute},
	} {
		if d, ok := schedNextDelay(sends, c.now, c.holding); !ok || d != c.want {
			t.Errorf("%v %v: %v, want %v", c.now, c.holding, d, c.want)
		}
	}
}

// g49Server is a lazy server whose Node is idle, with Go's timer set up
// (not running) and its broadcasts recorded.
func g49Server(t *testing.T) (*Server, *sql.DB, *router.Registry, *[]string) {
	t.Helper()
	db := routetest.DB(t, g49Schema)
	var sent []string
	b := nodebridge.New(func() string { return "127.0.0.1:1" }, "x")
	b.Idle = func() bool { return true }
	b.IdleSync = func(typ string, data any) { sent = append(sent, typ+" "+string(jsonx.Marshal(data))) }
	s := &Server{Child: nodechild.New(nodechild.Config{Lazy: true}), db: db, Bridge: b}
	s.sched = &schedTimer{kick: make(chan struct{}, 1)}
	reg := router.New("")
	s.registerSchedSendIdle(reg)
	return s, db, reg, &sent
}

func g49Meta(t *testing.T, db *sql.DB, id string) (meta, model, updated string) {
	t.Helper()
	var m sql.NullString
	if err := db.QueryRow(`SELECT metadata, model, updated_at FROM chat_threads WHERE id = ?`, id).Scan(&meta, &m, &updated); err != nil {
		t.Fatal(err)
	}
	return meta, m.String, updated
}

func TestG49Routes(t *testing.T) {
	s, db, reg, sent := g49Server(t)
	const path = "/api/threads/t1/scheduled-send"

	if o := routetest.Obj(t, reg, "GET", path, "", 200); string(jsonx.Marshal(o)) != `{"scheduledSend":null}` {
		t.Fatalf("get none: %s", jsonx.Marshal(o))
	}
	if o := routetest.Obj(t, reg, "PUT", "/api/threads/nope/scheduled-send", `{"text":"x","at":1}`, 404); string(jsonx.Marshal(o)) != `{"error":"thread not found"}` {
		t.Fatalf("404: %s", jsonx.Marshal(o))
	}
	if o := routetest.Obj(t, reg, "PUT", path, `{"at":1}`, 400); string(jsonx.Marshal(o)) != `{"error":"text is required"}` {
		t.Fatalf("400: %s", jsonx.Marshal(o))
	}
	if _, err := routetest.Do(t, reg, "PUT", path, `{"text":"x","at":"next tuesday"}`); err == nil {
		t.Fatal("Date.parse's other forms: answered in Go")
	}
	if _, err := routetest.Do(t, reg, "PUT", path, `{"text":"x","at":1,"model":7}`); err == nil {
		t.Fatal("a model not a string: answered in Go")
	}
	if len(*sent) != 0 {
		t.Fatalf("broadcast on a refused PUT: %v", *sent)
	}

	at := time.Now().Add(time.Hour).UnixMilli()
	o := routetest.Obj(t, reg, "PUT", path, `{"text":" 继续 ","at":`+jsonx.FormatNumber(float64(at))+`,"model":"anthropic:claude"}`, 200)
	got, _ := jsonx.AsObject(o.Val("scheduledSend"))
	if got == nil || got.Val("text") != "继续" || got.Val("at") != float64(at) {
		t.Fatalf("put: %s", jsonx.Marshal(o))
	}
	meta, model, updated := g49Meta(t, db, "t1")
	if !strings.HasPrefix(meta, `{"note":1,"scheduledSend":{"text":"继续","at":`) || model != "anthropic:claude" || updated == "2026-01-01T00:00:00.000Z" {
		t.Fatalf("row: %s %s %s", meta, model, updated)
	}
	if len(*sent) != 1 || !strings.HasPrefix((*sent)[0], `thread_updated {"id":"t1"`) {
		t.Fatalf("broadcast: %v", *sent)
	}
	select {
	case <-s.sched.kick:
	default:
		t.Fatal("timer not poked")
	}
	if o := routetest.Obj(t, reg, "GET", path, "", 200); !strings.HasPrefix(string(jsonx.Marshal(o)), `{"scheduledSend":{"text":"继续","at":`) {
		t.Fatalf("get: %s", jsonx.Marshal(o))
	}

	// Without a model the thread's stays; updatedAt is kept.
	db.Exec(`UPDATE chat_threads SET updated_at = 'u0' WHERE id = 't1'`)
	routetest.Obj(t, reg, "PUT", path, `{"text":"again","at":`+jsonx.FormatNumber(float64(at))+`}`, 200)
	if _, model, updated := g49Meta(t, db, "t1"); model != "anthropic:claude" || updated != "u0" {
		t.Fatalf("no model: %s %s", model, updated)
	}

	if o := routetest.Obj(t, reg, "DELETE", path, "", 200); string(jsonx.Marshal(o)) != `{"cancelled":"again"}` {
		t.Fatalf("delete: %s", jsonx.Marshal(o))
	}
	if meta, _, _ := g49Meta(t, db, "t1"); meta != `{"note":1,"scheduledSend":null}` {
		t.Fatalf("cleared: %s", meta)
	}
	if o := routetest.Obj(t, reg, "DELETE", path, "", 200); string(jsonx.Marshal(o)) != `{"cancelled":null}` {
		t.Fatalf("delete none: %s", jsonx.Marshal(o))
	}

	// Go's timer gone (Node asked for): Node answers.
	s.sched.stop()
	if _, err := routetest.Do(t, reg, "GET", path, ""); err == nil {
		t.Fatal("timer stopped: answered in Go")
	}
}

func TestG49Tick(t *testing.T) {
	_, db, _, sent := g49Server(t)
	now := 1_800_000_000_000.0
	busy := map[string]bool{}
	var turns []string
	var needs []string
	startBusy, startFail := false, false
	d := schedDeps{
		db:   func() *sql.DB { return db },
		busy: func(id string) bool { return busy[id] },
		startTurn: func(id string, frame []byte) (string, bool, bool) {
			if startBusy || startFail {
				return "", false, startBusy
			}
			turns = append(turns, string(frame))
			return "c1", true, false
		},
		broadcast: func(_ context.Context, row *jsonx.Object) {
			*sent = append(*sent, "thread_updated "+row.Val("id").(string))
		},
		need: func(r string) { needs = append(needs, r) },
		now:  func() float64 { return now },
	}
	set := func(id string, at float64) {
		t.Helper()
		meta := `{"scheduledSend":{"text":"继续","at":` + jsonx.FormatNumber(at) + `,"createdAt":1}}`
		if _, err := db.Exec(`UPDATE chat_threads SET metadata = ? WHERE id = ?`, meta, id); err != nil {
			t.Fatal(err)
		}
	}

	if _, armed, stop := schedTick(context.Background(), d); armed || stop {
		t.Fatalf("nothing scheduled: armed %v stop %v", armed, stop)
	}

	set("t1", now+90_000)
	if wait, armed, stop := schedTick(context.Background(), d); !armed || stop || wait != time.Minute {
		t.Fatalf("ahead: %v %v %v", wait, armed, stop)
	}

	now += 90_000
	busy["t1"] = true
	if wait, armed, _ := schedTick(context.Background(), d); !armed || wait != 3*time.Second || len(turns) != 0 {
		t.Fatalf("busy: %v %v %v", wait, armed, turns)
	}

	busy["t1"] = false
	if _, armed, stop := schedTick(context.Background(), d); armed || stop || len(turns) != 1 {
		t.Fatalf("due: %v %v %v", armed, stop, turns)
	}
	want := `{"type":"generate_response","data":{"threadId":"t1","model":"openai:gpt","userMessage":{"role":"user","parts":[{"type":"text","text":"继续"}]},"source":"scheduled-send","userMessageMetadata":{"almaScheduledSend":true}}}`
	if turns[0] != want {
		t.Fatalf("frame: %s", turns[0])
	}
	if meta, _, updated := g49Meta(t, db, "t1"); meta != `{"scheduledSend":null}` || updated != "2026-01-01T00:00:00.000Z" {
		t.Fatalf("cleared: %s %s", meta, updated)
	}
	if len(*sent) != 1 {
		t.Fatalf("broadcasts: %v", *sent)
	}

	// No model: dropped, as Node's.
	set("t2", now-1)
	if _, armed, _ := schedTick(context.Background(), d); armed || len(turns) != 1 {
		t.Fatalf("no model: %v %v", armed, turns)
	}
	if meta, _, _ := g49Meta(t, db, "t2"); meta != `{"scheduledSend":null}` {
		t.Fatalf("no model, cleared: %s", meta)
	}

	// The claim lost to a turn starting meanwhile: put back and held.
	set("t1", now-1)
	startBusy = true
	if wait, armed, stop := schedTick(context.Background(), d); !armed || stop || wait != 3*time.Second {
		t.Fatalf("claim lost: %v %v %v", wait, armed, stop)
	}
	if meta, _, _ := g49Meta(t, db, "t1"); !strings.Contains(meta, `"text":"继续"`) {
		t.Fatalf("not put back: %s", meta)
	}

	// Not sent at all: put back, and Node has it.
	startBusy, startFail = false, true
	if _, _, stop := schedTick(context.Background(), d); !stop || len(needs) != 1 {
		t.Fatalf("not sent: %v %v", stop, needs)
	}
	if meta, _, _ := g49Meta(t, db, "t1"); !strings.Contains(meta, `"text":"继续"`) {
		t.Fatalf("not put back: %s", meta)
	}

	// A row Go cannot read: Node's.
	db.Exec(`UPDATE chat_threads SET metadata = '{"scheduledSend":' WHERE id = 't2'`)
	needs = nil
	if _, _, stop := schedTick(context.Background(), d); !stop || len(needs) != 1 || needs[0] != "scheduled sends unreadable" {
		t.Fatalf("unreadable: %v %v", stop, needs)
	}
}

// A poke runs a tick at once; the timer ends with its context.
func TestG49Run(t *testing.T) {
	_, db, _, _ := g49Server(t)
	ticks := make(chan struct{}, 4)
	d := schedDeps{
		db:        func() *sql.DB { ticks <- struct{}{}; return db },
		busy:      func(string) bool { return false },
		startTurn: func(string, []byte) (string, bool, bool) { return "", true, false },
		broadcast: func(context.Context, *jsonx.Object) {},
		need:      func(string) {},
		now:       func() float64 { return float64(time.Now().UnixMilli()) },
	}
	ctx, cancel := context.WithCancel(context.Background())
	tm := &schedTimer{kick: make(chan struct{}, 1)}
	done := make(chan struct{})
	go func() { schedRun(ctx, tm, d, time.Hour); close(done) }()
	if !tm.poke() {
		t.Fatal("poke refused")
	}
	select {
	case <-ticks:
	case <-time.After(5 * time.Second):
		t.Fatal("no tick on a poke")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("timer did not end")
	}
	tm.stop()
	if tm.poke() {
		t.Fatal("poke after stop")
	}
}

// G49: a launch with a send no longer needs Node when Go holds them.
func TestG49BootNeed(t *testing.T) {
	db := routetest.DB(t, g49Schema)
	db.Exec(`UPDATE chat_threads SET metadata = '{"scheduledSend":{"text":"x","at":1}}' WHERE id = 't1'`)
	s := &Server{}
	if s.schedSendInGo() {
		t.Fatal("no child, no threads: in Go")
	}
	if r := scheduledSendBootNeed(context.Background(), db); r != "scheduled sends" {
		t.Fatalf("scan: %q", r)
	}
}
