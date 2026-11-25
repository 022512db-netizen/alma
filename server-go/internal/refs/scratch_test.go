package refs

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/store"
)

type effectLog struct {
	mu  sync.Mutex
	all []string
}

func (e *effectLog) add(inv *string, typ string, data any) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	s := ""
	if inv != nil {
		s = "invalidate " + *inv
	}
	if typ != "" {
		if s != "" {
			s += "; "
		}
		s += typ + " " + jsonx.MarshalString(data)
	}
	e.all = append(e.all, s)
	return nil
}

func (e *effectLog) take() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := e.all
	e.all = nil
	return out
}

type scratchEnv struct {
	s    *Service
	g    *router.Registry
	db   *sql.DB
	dir  string
	now  *atomic.Int64
	logs *effectLog
}

func scratchService(t *testing.T) *scratchEnv {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	for _, q := range []string{
		`CREATE TABLE scratch_references (id TEXT PRIMARY KEY, kind TEXT NOT NULL, label TEXT NOT NULL, payload TEXT NOT NULL DEFAULT '{}', thread_id TEXT, workspace_id TEXT, created_at TEXT NOT NULL, expires_at TEXT, expired_at TEXT, reminded_at TEXT, promoted_uri TEXT, cited_at TEXT)`,
		`CREATE TABLE chat_messages (id TEXT PRIMARY KEY, message TEXT)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	env := &scratchEnv{db: db, dir: dir, now: &atomic.Int64{}, logs: &effectLog{}}
	env.now.Store(time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC).UnixMilli())
	env.s = &Service{
		DB:      func() *sql.DB { return db },
		DataDir: dir,
		Now:     func() time.Time { return time.UnixMilli(env.now.Load()) },
		Effect:  env.logs.add,
	}
	env.g = router.New("")
	env.s.Register(env.g)
	return env
}

func (e *scratchEnv) create(t *testing.T, body string) *jsonx.Object {
	t.Helper()
	code, got, err := call(t, e.g, "POST", "/api/refs/scratch", body)
	if err != nil || code != 200 {
		t.Fatalf("create %s = %d %s (%v)", body, code, got, err)
	}
	v, _ := jsonx.Parse([]byte(got))
	o, _ := jsonx.AsObject(v)
	return o
}

func TestScratchCreateKinds(t *testing.T) {
	e := scratchService(t)
	text := e.create(t, `{"kind":"text","payload":{"text":"  first line\r\nsecond  ","url":"https://x.test/a","title":7},"threadId":"t1"}`)
	id := text.Val("id").(string)
	if !strings.HasPrefix(id, "scr-") || len(id) != 14 {
		t.Fatalf("id %q", id)
	}
	text.Delete("id")
	want := `{"uri":"alma://scratch/` + id + `","kind":"text","label":"first line","payload":{"text":"first line\nsecond","url":"https://x.test/a","title":7},"threadId":"t1","workspaceId":null,"createdAt":"2026-11-10T12:00:00.000Z","expiresAt":"2026-11-10T12:30:00.000Z","expiredAt":null,"promotedUri":null,"citedAt":null}`
	if got := jsonx.MarshalString(text); got != want {
		t.Fatalf("text:\n%s\nwant\n%s", got, want)
	}
	if got := e.logs.take(); len(got) != 1 || got[0] != `scratch_refs_changed {"reason":"created","ids":["`+id+`"]}` {
		t.Fatalf("effects %v", got)
	}

	web := e.create(t, `{"kind":"web","payload":{"url":" https://x.test/p ","title":"  "},"label":"  my   page "}`)
	if got := jsonx.MarshalString(web.Val("payload")); got != `{"url":"https://x.test/p"}` || web.Val("label") != "my page" {
		t.Fatalf("web: %s %v", got, web.Val("label"))
	}
	file := e.create(t, `{"kind":"file","payload":{"fileUri":"ALMA://file/ws1/src/a%20b.ts"}}`)
	if got := jsonx.MarshalString(file.Val("payload")); got != `{"fileUri":"alma://file/ws1/src/a%20b.ts"}` || file.Val("label") != "a b.ts" {
		t.Fatalf("file: %s %v", got, file.Val("label"))
	}

	long := strings.Repeat("ab ", 40)
	lab := e.create(t, `{"kind":"text","payload":{"text":"x"},"label":"`+long+`"}`)
	if l := lab.Val("label").(string); l != strings.TrimRight(long[:79], " ")+"…" {
		t.Fatalf("long label %q", l)
	}
	// A pair cut by the 40-unit fallback becomes U+FFFD, as SQLite stores it.
	emo := e.create(t, `{"kind":"text","payload":{"text":"`+strings.Repeat("a", 39)+`😀tail"}}`)
	if l := emo.Val("label"); l != strings.Repeat("a", 39)+"�" {
		t.Fatalf("emoji label %q", l)
	}

	for _, c := range [][2]string{
		{`{"kind":"text"}`, `{"error":"kind and payload are required"}`},
		{`{"kind":"nope","payload":{}}`, `{"error":"Unknown scratch kind \"nope\""}`},
		{`{"kind":5,"payload":{}}`, `{"error":"Unknown scratch kind \"5\""}`},
		{`{"kind":"text","payload":{"text":"  "}}`, `{"error":"Nothing to add: the text is empty"}`},
		{`{"kind":"text","payload":"str"}`, `{"error":"Nothing to add: the text is empty"}`},
		{`{"kind":"web","payload":{"url":"ftp://x"}}`, `{"error":"A web reference needs an http(s) URL"}`},
		{`{"kind":"file","payload":{"fileUri":"alma://project/p"}}`, `{"error":"A file reference needs an alma://file URI"}`},
		{`{"kind":"image","payload":{}}`, `{"error":"An image/media reference needs a URL or path"}`},
	} {
		if code, got, err := call(t, e.g, "POST", "/api/refs/scratch", c[0]); code != 400 || got != c[1] || err != nil {
			t.Errorf("%s = %d %s (%v), want %s", c[0], code, got, err, c[1])
		}
	}
	for _, body := range []string{
		`{"kind":"text","payload":{"text":5}}`,
		`{"kind":"text","payload":{"text":"x"},"label":3}`,
		`{"kind":"text","payload":{"text":"x"},"threadId":4}`,
		`{"kind":"text","payload":{"text":"\ud83d"}}`,
		`{"kind":"text","payload":{"text":"` + strings.Repeat("a", scratchMaxText-1) + `😀"}}`,
		`{"kind":"image","payload":{"url":"http://ex ample.test/a.png"}}`,
		`{"kind":"image","payload":{"url":"data:image/png;base64,@@@"}}`,
		`{"kind":"image","payload":{"url":"/a.png","filename":7}}`,
		`{"kind":"file","payload":{"fileUri":["alma://file/w/a"]}}`,
	} {
		if _, _, err := call(t, e.g, "POST", "/api/refs/scratch", body); !errors.Is(err, httpx.ErrDefer) {
			t.Errorf("%.80s: err %v, want defer", body, err)
		}
	}
	// A text cut at 50 000 units stays when no pair is split.
	big := e.create(t, `{"kind":"text","payload":{"text":"`+strings.Repeat("a", scratchMaxText+5)+`"}}`)
	if n := len(payloadField(big.Val("payload"), "text").(string)); n != scratchMaxText {
		t.Fatalf("clipped to %d", n)
	}
}

func TestScratchImageCopies(t *testing.T) {
	e := scratchService(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/pic.PNG":
			w.Header().Set("Content-Type", "image/png; x=1")
			w.Write([]byte("PNGDATA"))
		case "/big":
			w.Header().Set("Content-Length", "99999999")
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	e.s.HTTP = srv.Client()
	store := filepath.Join(e.dir, "scratch-references")

	img := e.create(t, `{"kind":"image","payload":{"url":"`+srv.URL+`/pic.PNG?x=1"}}`)
	id := img.Val("id").(string)
	p := payloadField(img.Val("payload"), "path").(string)
	if p != filepath.Join(store, id+".png") || img.Val("label") != "pic.PNG" {
		t.Fatalf("http copy: %s", jsonx.MarshalString(img))
	}
	if b, _ := os.ReadFile(p); string(b) != "PNGDATA" {
		t.Fatalf("copy holds %q", b)
	}
	if got := jsonx.MarshalString(img.Val("payload")); got != `{"url":"`+srv.URL+`/pic.PNG?x=1","mediaType":"image/png","path":`+jsonx.MarshalString(p)+`}` {
		t.Fatalf("payload %s", got)
	}

	for _, u := range []string{srv.URL + "/missing.png", srv.URL + "/big"} {
		m := e.create(t, `{"kind":"media","payload":{"url":"`+u+`","mediaType":"video/mp4"}}`)
		if got := jsonx.MarshalString(m.Val("payload")); got != `{"url":"`+u+`","mediaType":"video/mp4"}` {
			t.Fatalf("no copy for %s: %s", u, got)
		}
	}

	data := e.create(t, `{"kind":"image","payload":{"url":"data:image/gif;base64,R0lGOA==","filename":"x"}}`)
	dp := payloadField(data.Val("payload"), "path").(string)
	if b, _ := os.ReadFile(dp); string(b) != "GIF8" || !strings.HasSuffix(dp, data.Val("id").(string)) || data.Val("label") != "x" {
		t.Fatalf("data copy %s (%q)", jsonx.MarshalString(data), b)
	}
	if mt := payloadField(data.Val("payload"), "mediaType"); mt != "image/gif" {
		t.Fatalf("data media type %v", mt)
	}

	src := filepath.Join(e.dir, "in put.JPG")
	os.WriteFile(src, []byte("JPEG"), 0o600)
	urls := []string{src}
	if runtime.GOOS != "windows" {
		urls = append(urls, "file://"+strings.ReplaceAll(src, " ", "%20"))
	}
	for _, u := range urls {
		f := e.create(t, `{"kind":"image","payload":{"url":`+jsonx.MarshalString(u)+`}}`)
		fp, _ := payloadField(f.Val("payload"), "path").(string)
		if b, _ := os.ReadFile(fp); string(b) != "JPEG" || !strings.HasSuffix(fp, ".jpg") {
			t.Fatalf("%s: %s", u, jsonx.MarshalString(f))
		}
	}
	if l := e.create(t, `{"kind":"image","payload":{"url":"file:///nowhere/q.webp"}}`); payloadField(l.Val("payload"), "path") != nil || l.Val("label") != "q.webp" {
		t.Fatalf("missing file: %s", jsonx.MarshalString(l))
	}
}

func TestScratchURLHelpers(t *testing.T) {
	for _, c := range []struct {
		in, path   string
		parsed, ok bool
	}{
		{"http://h.test/a/b.png?q#f", "/a/b.png", true, true},
		{"https://u:p@h.test:8080", "/", true, true},
		{"http://127.0.0.1:1/x", "/x", true, true},
		{"http://h.test/a b<c>.png", "/a%20b%3Cc%3E.png", true, true},
		{"file:///Users/me/x%20y.png", "/Users/me/x%20y.png", true, true},
		{"data:image/png;base64,AAAA", "image/png;base64,AAAA", true, true},
		{"mailto:é", "%C3%A9", true, true},
		{"/abs/x.png", "", false, true},
		{"http:///x", "", false, true},
		{"http://1.2.3.999/x", "", false, false},
		{"http://h.test/../x", "", false, false},
		{"http:x", "", false, false},
		{"http://xn--a.test/x", "", false, false},
	} {
		p, parsed, ok := urlPathname(c.in)
		if p != c.path || parsed != c.parsed || ok != c.ok {
			t.Errorf("urlPathname(%q) = %q %v %v", c.in, p, parsed, ok)
		}
	}
	for in, want := range map[string]string{"a.b.c": ".c", ".bashrc": "", "a.": ".", "x/": "", "/a/b.c/": ".c", "..": "", "a..": "."} {
		if got := posixExtname(in); got != want {
			t.Errorf("extname(%q) = %q, want %q", in, got, want)
		}
	}
	if e, ok := extensionFor("http://h.test/x", "", "image/webp"); e != ".webp" || !ok {
		t.Errorf("by mime: %q", e)
	}
	if e, _ := extensionFor("http://h.test/x.longextension", "", ""); e != "" {
		t.Errorf("long ext: %q", e)
	}
	if e, _ := extensionFor("x", "A.TXT", ""); e != ".txt" {
		t.Errorf("filename ext: %q", e)
	}
}

func TestScratchDeleteAndPromote(t *testing.T) {
	e := scratchService(t)
	img := e.create(t, `{"kind":"image","payload":{"url":"data:,hi"},"threadId":"t"}`)
	id := img.Val("id").(string)
	p := payloadField(img.Val("payload"), "path").(string)
	e.logs.take()

	// promote: the image copy becomes the object and stops expiring.
	code, got, err := call(t, e.g, "POST", "/api/refs/scratch/"+id+"/promote", "")
	if err != nil || code != 200 {
		t.Fatalf("promote = %d %s %v", code, got, err)
	}
	v, _ := jsonx.Parse([]byte(got))
	res, _ := jsonx.AsObject(v)
	sc, _ := jsonx.AsObject(res.Val("scratch"))
	if res.Val("uri") != "alma://scratch/"+id || sc.Val("expiresAt") != nil || sc.Val("promotedUri") != "alma://scratch/"+id {
		t.Fatalf("promote: %s", got)
	}
	if ef := e.logs.take(); len(ef) != 1 || ef[0] != `invalidate alma://scratch/`+id+`; scratch_refs_changed {"reason":"promoted","ids":["`+id+`"]}` {
		t.Fatalf("promote effects %v", ef)
	}
	// Again: the stored answer, no write, the broadcast again.
	if _, again, _ := call(t, e.g, "POST", "/api/refs/scratch/"+id+"/promote", `{"threadId":"x"}`); again != got {
		t.Fatalf("again: %s", again)
	}

	file := e.create(t, `{"kind":"file","payload":{"fileUri":"alma://file/w/a.go"}}`)
	if _, got, _ := call(t, e.g, "POST", "/api/refs/scratch/"+file.Val("id").(string)+"/promote", ""); !strings.HasPrefix(got, `{"uri":"alma://file/w/a.go","label":"a.go",`) {
		t.Fatalf("file promote: %s", got)
	}
	text := e.create(t, `{"kind":"text","payload":{"text":"keep me"}}`)
	// G23: text promotes here (the contract pins the snippet); with no thread
	// on the row or in the body it is Node's 400.
	if code, got, err := call(t, e.g, "POST", "/api/refs/scratch/"+text.Val("id").(string)+"/promote", ""); err != nil || code != 400 || got != `{"error":"Open a conversation first: a kept passage becomes a snippet of that conversation"}` {
		t.Fatalf("text promote: %v %d %s", err, code, got)
	}
	noCopy := e.create(t, `{"kind":"media","payload":{"url":"relative/x.mp3"}}`)
	if code, got, _ := call(t, e.g, "POST", "/api/refs/scratch/"+noCopy.Val("id").(string)+"/promote", ""); code != 400 || got != `{"error":"No stored copy to keep — add it again from its file"}` {
		t.Fatalf("no copy: %d %s", code, got)
	}
	if code, got, _ := call(t, e.g, "POST", "/api/refs/scratch/scr-none/promote", ""); code != 400 || got != `{"error":"Reference not found"}` {
		t.Fatalf("missing: %d %s", code, got)
	}

	// delete: uncited → row and copy gone; cited → leaves the tray, keeps content.
	e.logs.take()
	if _, got, _ := call(t, e.g, "DELETE", "/api/refs/scratch/"+id, ""); got != `{"ok":true}` {
		t.Fatalf("delete: %s", got)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatalf("copy kept: %v", err)
	}
	if ef := e.logs.take(); len(ef) != 1 || ef[0] != `invalidate alma://scratch/`+id+`; scratch_refs_changed {"reason":"deleted","ids":["`+id+`"]}` {
		t.Fatalf("delete effects %v", ef)
	}
	if _, got, _ := call(t, e.g, "DELETE", "/api/refs/scratch/"+id, ""); got != `{"ok":false}` || len(e.logs.take()) != 0 {
		t.Fatalf("delete again: %s", got)
	}
	tid := text.Val("id").(string)
	e.db.Exec(`INSERT INTO chat_messages VALUES ('m', ?)`, `{"text":"see @[x](alma://scratch/`+tid+`)"}`)
	call(t, e.g, "DELETE", "/api/refs/scratch/"+tid, "")
	var expired, cited, payload string
	e.db.QueryRow(`SELECT expired_at, cited_at, payload FROM scratch_references WHERE id = ?`, tid).Scan(&expired, &cited, &payload)
	if expired != "2026-11-10T12:00:00.000Z" || cited != expired || payload != `{"text":"keep me"}` {
		t.Fatalf("cited delete: %s %s %s", expired, cited, payload)
	}
	// An expired, uncited row cannot be promoted.
	e.db.Exec(`UPDATE scratch_references SET expired_at = 'x', cited_at = NULL WHERE id = ?`, tid)
	if code, got, _ := call(t, e.g, "POST", "/api/refs/scratch/"+tid+"/promote", ""); code != 400 || got != `{"error":"This reference has expired"}` {
		t.Fatalf("expired: %d %s", code, got)
	}
	// The list holds live rows only, newest first.
	e.now.Add(1000)
	late := e.create(t, `{"kind":"text","payload":{"text":"late"}}`)
	_, got, _ = call(t, e.g, "GET", "/api/refs/scratch", "")
	if !strings.HasPrefix(got, `{"items":[{"id":"`+late.Val("id").(string)+`"`) || strings.Contains(got, tid) {
		t.Fatalf("list: %s", got)
	}
	// Without the data dir (the tray is Node's) everything defers.
	e.s.DataDir = ""
	if _, _, err := call(t, e.g, "GET", "/api/refs/scratch", ""); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("no data dir: %v", err)
	}
}

func TestScratchSweep(t *testing.T) {
	e := scratchService(t)
	a := e.create(t, `{"kind":"image","payload":{"url":"data:,a"},"label":"A"}`)
	b := e.create(t, `{"kind":"text","payload":{"text":"b"},"label":"B"}`)
	aid, bid := a.Val("id").(string), b.Val("id").(string)
	ap := payloadField(a.Val("payload"), "path").(string)
	e.db.Exec(`INSERT INTO chat_messages VALUES ('m', ?)`, "alma://scratch/"+bid)
	e.logs.take()
	ctx := context.Background()

	e.now.Add((26 * time.Minute).Milliseconds())
	if err := e.s.SweepScratch(ctx); err != nil || len(e.logs.take()) != 0 {
		t.Fatalf("early sweep: %v", err)
	}
	e.now.Add((time.Minute + time.Second).Milliseconds()) // 2:59 left
	e.s.SweepScratch(ctx)
	ef := e.logs.take()
	if len(ef) != 2 || !strings.Contains(ef[0], `scratch_ref_expiring {"id":"`) || !strings.Contains(ef[1], `"expiresAt":"2026-11-10T12:30:00.000Z"`) {
		t.Fatalf("remind: %v", ef)
	}
	e.s.SweepScratch(ctx)
	if ef := e.logs.take(); len(ef) != 0 {
		t.Fatalf("reminded twice: %v", ef)
	}
	e.now.Add((3 * time.Minute).Milliseconds())
	e.s.SweepScratch(ctx)
	ef = e.logs.take()
	if len(ef) != 3 || ef[2] != `scratch_refs_changed {"reason":"expired","ids":["`+bid+`","`+aid+`"]}` && ef[2] != `scratch_refs_changed {"reason":"expired","ids":["`+aid+`","`+bid+`"]}` {
		t.Fatalf("expire: %v", ef)
	}
	if _, err := os.Stat(ap); !os.IsNotExist(err) {
		t.Fatal("expired copy kept")
	}
	var pa, pb, cb string
	e.db.QueryRow(`SELECT payload FROM scratch_references WHERE id = ?`, aid).Scan(&pa)
	e.db.QueryRow(`SELECT payload, cited_at FROM scratch_references WHERE id = ?`, bid).Scan(&pb, &cb)
	if pa != "{}" || pb != `{"text":"b"}` || cb == "" {
		t.Fatalf("after expiry: %s / %s %s", pa, pb, cb)
	}
	if _, got, _ := call(t, e.g, "GET", "/api/refs/scratch", ""); got != `{"items":[]}` {
		t.Fatalf("list after expiry: %s", got)
	}
}

// The clock under -race: concurrent routes while it ticks, and it stops
// with its context.
func TestScratchClockRuns(t *testing.T) {
	e := scratchService(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		e.s.RunScratchClock(ctx, func(context.Context) error { return nil }, 5*time.Millisecond)
		close(done)
	}()
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 5; j++ {
				call(t, e.g, "POST", "/api/refs/scratch", `{"kind":"text","payload":{"text":"x"}}`)
				e.now.Add((31 * time.Minute).Milliseconds())
				call(t, e.g, "GET", "/api/refs/scratch", "")
			}
		}()
	}
	wg.Wait()
	deadline := time.Now().Add(5 * time.Second)
	for {
		var n int
		e.db.QueryRow(`SELECT count(*) FROM scratch_references WHERE expired_at IS NULL`).Scan(&n)
		if n == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d rows never expired", n)
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("clock did not stop")
	}
	// A ready gate that fails keeps the clock from starting at all.
	e.s.RunScratchClock(context.Background(), func(context.Context) error { return errors.New("no") }, time.Millisecond)
}
