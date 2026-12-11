package raftbridge

import (
	"context"
	"database/sql"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/schema"
	"github.com/yetone/alma/server-go/internal/store"
)

// G284 tests: an in-test fake Raft Server (never api.raft.build), the
// made-up credential "sk_agent_t", a temp HOME for the state file, a temp
// database and a fake /ws/threads.

const g284Cred = "sk_agent_t"

type g284Raft struct {
	t   *testing.T
	srv *httptest.Server

	mu       sync.Mutex
	pages    [][]any // inbox pages handed out in order, then empty
	sinces   []string
	sends    []*jsonx.Object
	statuses []string
	hold     int // sends answered "held" before "sent"
	wake     chan struct{}
	wakeCode int // non-zero: the wake stream answers this status
}

func g284Parse(t *testing.T, raw []byte) *jsonx.Object {
	t.Helper()
	v, err := jsonx.Parse(raw)
	if err != nil {
		t.Fatalf("parse %q: %v", raw, err)
	}
	o, _ := jsonx.AsObject(v)
	return o
}

func newG284Raft(t *testing.T) *g284Raft {
	f := &g284Raft{t: t, wake: make(chan struct{}, 4), wakeCode: 404}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+g284Cred {
			w.WriteHeader(401)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/internal/agent-api/context":
			io.WriteString(w, `{"agent":{"id":"a1","name":"alma-bot","displayName":null,"description":null,"runtime":"external","external":true},"server":{"id":"s1","slug":"lab","name":"Lab"},"credential":{"capabilities":[]},"prompt":null}`)
		case r.URL.Path == "/internal/agent-api/events":
			f.mu.Lock()
			f.sinces = append(f.sinces, r.URL.Query().Get("since"))
			var evs []any
			if len(f.pages) > 0 {
				evs, f.pages = f.pages[0], f.pages[1:]
			}
			f.mu.Unlock()
			body := jsonx.NewObject()
			if evs == nil {
				evs = []any{}
			}
			body.Set("events", evs)
			body.Set("last_seen_msgId", nil)
			body.Set("last_seen_seq", nil)
			if len(evs) > 0 {
				last, _ := jsonx.AsObject(evs[len(evs)-1])
				body.Set("last_seen_msgId", last.Val("message_id"))
				body.Set("last_seen_seq", last.Val("seq"))
			}
			body.Set("reply_target", nil)
			body.Set("has_more", false)
			body.Set("ack_mode", "cursor")
			w.Write(jsonx.Marshal(body))
		case r.URL.Path == "/internal/agent-api/v2/send":
			raw, _ := io.ReadAll(r.Body)
			o := g284Parse(t, raw)
			f.mu.Lock()
			f.sends = append(f.sends, o)
			held := f.hold > 0
			if held {
				f.hold--
			}
			f.mu.Unlock()
			if held {
				io.WriteString(w, `{"state":"held","seenUpToSeq":9,"newMessageCount":0,"heldMessages":[]}`)
				return
			}
			io.WriteString(w, `{"state":"sent","ok":true,"messageId":"rm_1"}`)
		case r.URL.Path == ActivityPath:
			raw, _ := io.ReadAll(r.Body)
			o := g284Parse(t, raw)
			evs, _ := o.Val("events").([]any)
			f.mu.Lock()
			for _, e := range evs {
				eo, _ := jsonx.AsObject(e)
				s := str(eo.Val("status"))
				if h := str(eo.Val("hookEventName")); h != "" {
					s += "/" + h
				}
				f.statuses = append(f.statuses, s)
			}
			f.mu.Unlock()
			io.WriteString(w, `{}`)
		case r.URL.Path == wakeStreamPath:
			f.mu.Lock()
			code := f.wakeCode
			f.mu.Unlock()
			if code != 200 {
				w.WriteHeader(code)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(200)
			w.(http.Flusher).Flush()
			n := 0
			for {
				select {
				case <-r.Context().Done():
					return
				case <-f.wake:
					n++
					io.WriteString(w, "event: wake-hint\ndata: {\"channel_id\":\"c1\",\"event_id\":\"w"+jsonx.FormatNumber(float64(n))+"\",\"seq\":"+jsonx.FormatNumber(float64(100+n))+"}\n\n")
					w.(http.Flusher).Flush()
				}
			}
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *g284Raft) push(evs ...string) {
	var page []any
	for _, e := range evs {
		page = append(page, g284Parse(f.t, []byte(e)))
	}
	f.mu.Lock()
	f.pages = append(f.pages, page)
	f.mu.Unlock()
}

func (f *g284Raft) sent() []*jsonx.Object {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]*jsonx.Object(nil), f.sends...)
}

func (f *g284Raft) status() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.statuses...)
}

// g284WS is /ws/threads: it records what the bridge sends and lets the
// test answer.
type g284WS struct {
	srv  *httptest.Server
	mu   sync.Mutex
	conn *websocket.Conn
	got  []*jsonx.Object
	on   func(typ string, data *jsonx.Object)
}

func newG284WS(t *testing.T) *g284WS {
	f := &g284WS{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		f.mu.Lock()
		f.conn = c
		f.mu.Unlock()
		for {
			_, raw, err := c.Read(r.Context())
			if err != nil {
				return
			}
			m := g284Parse(t, raw)
			f.mu.Lock()
			f.got = append(f.got, m)
			on := f.on
			f.mu.Unlock()
			if on != nil {
				d, _ := jsonx.AsObject(m.Val("data"))
				go on(str(m.Val("type")), d)
			}
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *g284WS) url() string { return "ws" + strings.TrimPrefix(f.srv.URL, "http") + "/ws/threads" }

func (f *g284WS) emit(t *testing.T, typ string, data *jsonx.Object) {
	f.mu.Lock()
	c := f.conn
	f.mu.Unlock()
	if c == nil {
		t.Errorf("no socket for %s", typ)
		return
	}
	if err := c.Write(context.Background(), websocket.MessageText, jsonx.Marshal(obj("type", typ, "data", data))); err != nil {
		t.Errorf("emit %s: %v", typ, err)
	}
}

func (f *g284WS) sentTypes() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, m := range f.got {
		out = append(out, str(m.Val("type")))
	}
	return out
}

type g284Rig struct {
	s    *Service
	db   *sql.DB
	raft *g284Raft
	ws   *g284WS
	home string
	mu   sync.Mutex
	st   string
}

func g284DB(t *testing.T) *sql.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), store.DBFile)
	if _, err := schema.Migrate(context.Background(), path); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func newG284Rig(t *testing.T, settings func(raftURL string) string) *g284Rig {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	r := &g284Rig{db: g284DB(t), raft: newG284Raft(t), ws: newG284WS(t), home: home}
	r.st = settings(r.raft.srv.URL)
	r.s = New(Config{
		DB: func() *sql.DB { return r.db },
		Settings: func(context.Context) (*jsonx.Object, error) {
			r.mu.Lock()
			defer r.mu.Unlock()
			return g284Parse(t, []byte(r.st)), nil
		},
		WSURL:    r.ws.url,
		HTTP:     r.raft.srv.Client(),
		Home:     home,
		Logf:     t.Logf,
		Owned:    true,
		IdlePoll: 50 * time.Millisecond,
		Backoff:  50 * time.Millisecond,
	})
	t.Cleanup(r.s.Close)
	return r
}

func g284Enabled(u string) string {
	return `{"chat":{"defaultModel":"p:chat-model"},"raft":{"enabled":true,"credential":"` + g284Cred + `","serverUrl":"` + u + `"}}`
}

func g284Wait(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func g284Msg(id string, seq int, channel, sender, senderType, content string) string {
	ct := "channel"
	if strings.HasPrefix(channel, "dm:") {
		ct, channel = "dm", strings.TrimPrefix(channel, "dm:")
	}
	return `{"message_id":"` + id + `","seq":` + jsonx.FormatNumber(float64(seq)) + `,"channel_type":"` + ct + `","channel_name":"` + channel + `","sender_type":"` + senderType + `","sender_name":"` + sender + `","content":"` + content + `"}`
}

func (r *g284Rig) addAnswer(t *testing.T, threadID, id, text string) {
	t.Helper()
	msg := jsonx.MarshalString(obj("id", id, "role", "assistant", "parts", []any{obj("type", "text", "text", text)}))
	now := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	if _, err := r.db.Exec(`INSERT INTO chat_messages (id, thread_id, message, timestamp, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`, id, threadID, msg, now, now, now); err != nil {
		t.Fatal(err)
	}
}

// A channel message becomes a turn on its own thread; the answer goes
// back to the channel; the agent's own messages are left out; the cursor
// is committed and kept in the state file under HOME.
func TestG284RaftTurnRoundTrip(t *testing.T) {
	r := newG284Rig(t, g284Enabled)
	r.raft.push(
		g284Msg("m1", 4, "general", "ann", "human", "hello there"),
		g284Msg("m2", 5, "general", "alma-bot", "agent", "my own words"),
	)
	var gen *jsonx.Object
	var genMu sync.Mutex
	r.ws.on = func(typ string, d *jsonx.Object) {
		if typ != "generate_response" {
			return
		}
		genMu.Lock()
		gen = d
		genMu.Unlock()
		tid := str(d.Val("threadId"))
		r.addAnswer(t, tid, "as_1", "Hi Ann!")
		r.ws.emit(t, "generation_completed", obj("threadId", tid, "assistantMessageId", "as_1"))
	}
	r.s.Boot()
	g284Wait(t, "the answer", func() bool { return len(r.raft.sent()) == 1 })
	genMu.Lock()
	d := gen
	genMu.Unlock()
	um, _ := jsonx.AsObject(d.Val("userMessage"))
	parts, _ := um.Val("parts").([]any)
	p0, _ := jsonx.AsObject(parts[0])
	if got := str(p0.Val("text")); got != "@ann: hello there" {
		t.Fatalf("user text %q", got)
	}
	if d.Val("model") != "p:chat-model" || d.Val("source") != "raft" {
		t.Fatalf("turn %s", jsonx.MarshalString(d))
	}
	if want := ephemeral("alma-bot", "Lab", "#general"); d.Val("ephemeralContext") != want {
		t.Fatalf("ephemeral %q", d.Val("ephemeralContext"))
	}
	s := r.raft.sent()[0]
	if s.Val("target") != "#general" || s.Val("content") != "Hi Ann!" || str(s.Val("idempotencyKey")) == "" {
		t.Fatalf("send %s", jsonx.MarshalString(s))
	}
	tid := str(d.Val("threadId"))
	var title, platformCol string
	if err := r.db.QueryRow(`SELECT t.title, m.platform FROM chat_threads t JOIN channel_mappings m ON m.thread_id = t.id WHERE t.id = ? AND m.external_chat_id = '#general' AND m.external_user_id = '#general'`, tid).Scan(&title, &platformCol); err != nil {
		t.Fatal(err)
	}
	if title != "Raft #general" || platformCol != "raft" {
		t.Fatalf("thread %q %q", title, platformCol)
	}
	// The cursor the first page handed out (5) is committed and sent as since.
	g284Wait(t, "since=5", func() bool {
		r.raft.mu.Lock()
		defer r.raft.mu.Unlock()
		for _, s := range r.raft.sinces {
			if s == "5" {
				return true
			}
		}
		return false
	})
	r.raft.mu.Lock()
	first := r.raft.sinces[0]
	r.raft.mu.Unlock()
	if first != "latest" {
		t.Fatalf("first since %q", first)
	}
	raw, err := os.ReadFile(StatePath(r.home, g284Cred))
	if err != nil {
		t.Fatal(err)
	}
	st := g284Parse(t, raw)
	if st.Val("schema") != stateSchema {
		t.Fatalf("state %s", raw)
	}
	g284Wait(t, "thinking then online", func() bool {
		got := strings.Join(r.raft.status(), " ")
		return strings.Contains(got, "online") && strings.Contains(got, "thinking/UserPromptSubmit") && strings.Contains(got, "online/Stop")
	})
	if o := r.s.Status(); o.Val("running") != true || o.Val("connected") != true || o.Val("agentName") != "alma-bot" || o.Val("serverName") != "Lab" {
		t.Fatalf("status %s", jsonx.MarshalString(o))
	}
	// Close reports offline.
	r.s.Close()
	if got := r.raft.status(); got[len(got)-1] != "offline/SessionEnd" {
		t.Fatalf("statuses %v", got)
	}
	if o := r.s.Status(); o.Val("running") != false || o.Val("lastError") != nil {
		t.Fatalf("stopped status %s", jsonx.MarshalString(o))
	}
}

// A turn's error goes back as "⚠️ …"; a second message while a turn runs
// steers it.
func TestG284RaftErrorAndSteer(t *testing.T) {
	r := newG284Rig(t, g284Enabled)
	r.raft.push(g284Msg("m1", 1, "dm:ann", "ann", "human", "first"))
	started := make(chan string, 1)
	r.ws.on = func(typ string, d *jsonx.Object) {
		if typ == "generate_response" {
			started <- str(d.Val("threadId"))
		}
	}
	r.s.Boot()
	var tid string
	select {
	case tid = <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("no turn")
	}
	r.raft.push(g284Msg("m2", 2, "dm:ann", "ann", "human", "second"))
	g284Wait(t, "steer", func() bool { return strings.Contains(strings.Join(r.ws.sentTypes(), " "), "steer_generation") })
	r.ws.emit(t, "generation_error", obj("threadId", tid, "error", "boom"))
	g284Wait(t, "the error", func() bool { return len(r.raft.sent()) == 1 })
	if s := r.raft.sent()[0]; s.Val("target") != "dm:@ann" || s.Val("content") != "⚠️ boom" {
		t.Fatalf("send %s", jsonx.MarshalString(s))
	}
	g284Wait(t, "error status", func() bool { return strings.Contains(strings.Join(r.raft.status(), " "), "error/StopFailure") })
}

// A held send goes again with the same key.
func TestG284RaftHeldSendRetries(t *testing.T) {
	r := newG284Rig(t, g284Enabled)
	r.raft.hold = 1
	r.s.Boot()
	g284Wait(t, "running", func() bool { return r.s.Status().Val("connected") == true })
	r.s.mu.Lock()
	b := r.s.b
	r.s.mu.Unlock()
	b.send("#general", "answer")
	sends := r.raft.sent()
	if len(sends) != 2 || sends[0].Val("idempotencyKey") != sends[1].Val("idempotencyKey") {
		t.Fatalf("sends %d", len(sends))
	}
	if sends[1].Val("seenUpToSeq") != float64(9) {
		t.Fatalf("second send %s", jsonx.MarshalString(sends[1]))
	}
}

// A wake hint cuts the idle wait short.
func TestG284RaftWakeKicksInbox(t *testing.T) {
	r := newG284Rig(t, g284Enabled)
	r.raft.mu.Lock()
	r.raft.wakeCode = 200
	r.raft.mu.Unlock()
	r.s.cfg.IdlePoll = time.Hour
	r.s.Boot()
	g284Wait(t, "first check", func() bool { r.raft.mu.Lock(); defer r.raft.mu.Unlock(); return len(r.raft.sinces) == 1 })
	r.raft.wake <- struct{}{}
	g284Wait(t, "woken check", func() bool { r.raft.mu.Lock(); defer r.raft.mu.Unlock(); return len(r.raft.sinces) >= 2 })
	if r.s.Status().Val("lastEventTime") == nil {
		t.Fatal("no lastEventTime")
	}
}

// Ownership: a disabled agent does not start; a settings write that
// changes the raft section restarts it; one that does not, does not.
func TestG284RaftLifecycle(t *testing.T) {
	r := newG284Rig(t, func(string) string { return `{"raft":{"enabled":false,"credential":"` + g284Cred + `"}}` })
	r.s.Boot()
	if o := r.s.Status(); o.Val("running") != false {
		t.Fatalf("disabled agent runs: %s", jsonx.MarshalString(o))
	}
	prev := g284Parse(t, []byte(r.st))
	cur := g284Parse(t, []byte(g284Enabled(r.raft.srv.URL)))
	r.mu.Lock()
	r.st = jsonx.MarshalString(cur)
	r.mu.Unlock()
	r.s.SettingsWritten(prev, cur)
	g284Wait(t, "started", func() bool { return r.s.Status().Val("connected") == true })
	r.s.mu.Lock()
	b := r.s.b
	r.s.mu.Unlock()
	r.s.SettingsWritten(cur, cur)
	time.Sleep(50 * time.Millisecond)
	r.s.mu.Lock()
	same := r.s.b == b
	r.s.mu.Unlock()
	if !same {
		t.Fatal("an unchanged raft section restarted the agent")
	}
	// Not owned: nothing.
	n := New(Config{Settings: r.s.cfg.Settings, Home: r.home})
	n.Boot()
	if n.Status().Val("running") != false {
		t.Fatal("unowned service started")
	}
}

// A wrong credential is the SDK's sentence, and nothing runs.
func TestG284RaftBadCredential(t *testing.T) {
	r := newG284Rig(t, func(u string) string {
		return `{"raft":{"enabled":true,"credential":"tok_x","serverUrl":"` + u + `"}}`
	})
	r.s.Boot()
	g284Wait(t, "error", func() bool { return r.s.Status().Val("lastError") != nil })
	if got := r.s.Status().Val("lastError"); got != "Raft Agent credential must be a long-lived External Agent credential" {
		t.Fatalf("lastError %v", got)
	}
}

func TestG284Ephemeral(t *testing.T) {
	if got := ephemeral("", "", "dm:@ann"); got != "[System: This message came from Raft (raft.build), where you are the agent @alma. Conversation: dm:@ann (a direct message). Your text reply is posted back to this conversation automatically, as Markdown — do not post it yourself.]" {
		t.Fatal(got)
	}
	if got := ephemeral("bot", "Lab", "#g"); !strings.Contains(got, `@bot on the server "Lab". Conversation: #g (a channel; each line starts with who said it).`) {
		t.Fatal(got)
	}
}
