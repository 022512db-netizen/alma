package telegram

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/authbase"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/providers"
)

type call struct {
	mode, method, url string
	headers           []providers.Header
	body              []byte
}

// fakeFetch records calls and answers through fn.
type fakeFetch struct {
	mu    sync.Mutex
	calls []call
	fn    func(ctx context.Context, c call) (*providers.FetchResult, error)
}

func (f *fakeFetch) fetch(ctx context.Context, mode, method, u string, headers []providers.Header, body []byte) (*providers.FetchResult, error) {
	c := call{mode, method, u, headers, append([]byte(nil), body...)}
	if body == nil {
		c.body = nil
	}
	f.mu.Lock()
	f.calls = append(f.calls, c)
	f.mu.Unlock()
	return f.fn(ctx, c)
}

func (f *fakeFetch) all() []call {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]call(nil), f.calls...)
}

func jsonRes(status int, body string) *providers.FetchResult {
	return &providers.FetchResult{Status: status, StatusText: http.StatusText(status), Header: http.Header{"Content-Type": {"application/json"}}, Body: []byte(body)}
}

func noSleep(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(time.Millisecond):
	}
}

// --- wire ---

func TestWirePassesBytesAndHeaders(t *testing.T) {
	ff := &fakeFetch{fn: func(_ context.Context, c call) (*providers.FetchResult, error) {
		r := jsonRes(200, `{"ok":true}`)
		r.Header.Set("Content-Length", "11")
		r.Header.Set("X-Up", "1")
		return r, nil
	}}
	rt := New(Config{Fetch: ff.fetch})
	body := []byte("--b\r\nContent-Disposition: form-data; name=\"photo\"; filename=\"a.png\"\r\n\r\n\x89PNG\x00\xff\r\n--b--\r\n")
	req := httptest.NewRequest("POST", WirePath, bytes.NewReader(body))
	req.Header.Set(hTarget, url.PathEscape("https://api.telegram.org/bot1:x/sendPhoto"))
	req.Header.Set(hHeaders, url.PathEscape(`[["x-a","1"]]`))
	req.Header.Set(hMode, "net")
	req.Header.Set("Content-Type", "multipart/form-data; boundary=b")
	w := httptest.NewRecorder()
	rt.ServeWire(w, req)
	if w.Header().Get(hWire) != "ok" || w.Code != 200 || w.Body.String() != `{"ok":true}` {
		t.Fatalf("answer %d %v %q", w.Code, w.Header(), w.Body.String())
	}
	if w.Header().Get("Content-Length") != "" || w.Header().Get("X-Up") != "1" || w.Header().Get(hStatusText) != "OK" {
		t.Fatalf("headers %v", w.Header())
	}
	c := ff.all()[0]
	if c.mode != "net" || c.method != "POST" || c.url != "https://api.telegram.org/bot1:x/sendPhoto" || !bytes.Equal(c.body, body) {
		t.Fatalf("call %+v", c)
	}
	if len(c.headers) != 2 || c.headers[0] != (providers.Header{Name: "x-a", Value: "1"}) || c.headers[1].Value != "multipart/form-data; boundary=b" {
		t.Fatalf("headers %+v", c.headers)
	}
}

func TestWireCallerContentTypeWins(t *testing.T) {
	ff := &fakeFetch{fn: func(context.Context, call) (*providers.FetchResult, error) { return jsonRes(200, "{}"), nil }}
	rt := New(Config{Fetch: ff.fetch})
	req := httptest.NewRequest("POST", WirePath, strings.NewReader(`{"a":1}`))
	req.Header.Set(hTarget, url.PathEscape("https://api.telegram.org/bot1:x/sendMessage"))
	req.Header.Set(hHeaders, url.PathEscape(`[["content-type","application/json"]]`))
	req.Header.Set("Content-Type", "text/plain;charset=UTF-8")
	rt.ServeWire(httptest.NewRecorder(), req)
	c := ff.all()[0]
	if len(c.headers) != 1 || c.headers[0].Value != "application/json" || string(c.body) != `{"a":1}` {
		t.Fatalf("call %+v", c)
	}
}

func TestWireGetHasNoBody(t *testing.T) {
	ff := &fakeFetch{fn: func(context.Context, call) (*providers.FetchResult, error) { return jsonRes(200, "{}"), nil }}
	rt := New(Config{Fetch: ff.fetch})
	req := httptest.NewRequest("GET", WirePath, nil)
	req.Header.Set(hTarget, url.PathEscape("https://api.telegram.org/file/bot1:x/a b.jpg"))
	req.Header.Set(hMode, "bare")
	rt.ServeWire(httptest.NewRecorder(), req)
	c := ff.all()[0]
	if c.body != nil || c.mode != "bare" || c.url != "https://api.telegram.org/file/bot1:x/a b.jpg" || len(c.headers) != 0 {
		t.Fatalf("call %+v", c)
	}
}

func TestWireRejectsOtherOrigins(t *testing.T) {
	ff := &fakeFetch{fn: func(context.Context, call) (*providers.FetchResult, error) { return jsonRes(200, "{}"), nil }}
	rt := New(Config{Fetch: ff.fetch})
	for _, target := range []string{"", "https://example.com/", "https://api.telegram.org.evil/"} {
		req := httptest.NewRequest("GET", WirePath, nil)
		req.Header.Set(hTarget, url.PathEscape(target))
		w := httptest.NewRecorder()
		rt.ServeWire(w, req)
		if w.Code != 400 {
			t.Fatalf("%q: %d", target, w.Code)
		}
	}
	if len(ff.all()) != 0 {
		t.Fatal("fetched")
	}
}

func TestWireErrorsAndDefer(t *testing.T) {
	for _, tc := range []struct {
		err        error
		wire, kind string
		msg        string
	}{
		{errors.New("fetch failed"), "error", "type", "fetch failed"},
		{errors.New("Request timeout: no response headers within 30s (x)"), "error", "error", "Request timeout: no response headers within 30s (x)"},
		{providers.ErrUnportedFetch, "defer", "", ""},
	} {
		ff := &fakeFetch{fn: func(context.Context, call) (*providers.FetchResult, error) { return nil, tc.err }}
		rt := New(Config{Fetch: ff.fetch})
		req := httptest.NewRequest("POST", WirePath, nil)
		req.Header.Set(hTarget, url.PathEscape("https://api.telegram.org/bot1:x/getMe"))
		w := httptest.NewRecorder()
		rt.ServeWire(w, req)
		got, _ := url.PathUnescape(w.Header().Get(hError))
		if w.Header().Get(hWire) != tc.wire || w.Header().Get(hErrorKind) != tc.kind || got != tc.msg {
			t.Fatalf("%v: %v", tc.err, w.Header())
		}
	}
}

func TestWireCallerAbortCancelsFetch(t *testing.T) {
	started := make(chan struct{})
	ff := &fakeFetch{fn: func(ctx context.Context, _ call) (*providers.FetchResult, error) {
		close(started)
		<-ctx.Done()
		return nil, ctx.Err()
	}}
	rt := New(Config{Fetch: ff.fetch})
	ctx, cancel := context.WithCancel(context.Background())
	req := httptest.NewRequest("POST", WirePath, nil).WithContext(ctx)
	req.Header.Set(hTarget, url.PathEscape("https://api.telegram.org/bot1:x/getUpdates"))
	done := make(chan struct{})
	w := httptest.NewRecorder()
	go func() { rt.ServeWire(w, req); close(done) }()
	<-started
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("wire did not return")
	}
	if w.Header().Get(hWire) != "" {
		t.Fatalf("answered %v", w.Header())
	}
}

// --- poll ---

type rtRecorder struct {
	mu    sync.Mutex
	calls []*jsonx.Object
	fn    func(b *jsonx.Object) (*jsonx.Object, error)
}

func (r *rtRecorder) rt(_ context.Context, b *jsonx.Object) (*jsonx.Object, error) {
	r.mu.Lock()
	r.calls = append(r.calls, b)
	r.mu.Unlock()
	return r.fn(b)
}

func (r *rtRecorder) all() []*jsonx.Object {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]*jsonx.Object(nil), r.calls...)
}

var errGone = errors.New("gone")

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func TestPollDeliversInOrderWithNodeOffset(t *testing.T) {
	var n int
	var mu sync.Mutex
	ff := &fakeFetch{fn: func(ctx context.Context, c call) (*providers.FetchResult, error) {
		mu.Lock()
		n++
		k := n
		mu.Unlock()
		switch k {
		case 1:
			return jsonRes(200, `{"ok":true,"result":[{"update_id":7,"message":{"text":"a"}},{"update_id":8}]}`), nil
		case 2:
			return jsonRes(200, `{"ok":true,"result":[]}`), nil
		case 3:
			return jsonRes(200, `{"ok":true,"result":[{"update_id":9}]}`), nil
		}
		<-ctx.Done()
		return nil, ctx.Err()
	}}
	rec := &rtRecorder{fn: func(b *jsonx.Object) (*jsonx.Object, error) {
		last := b.Val("updates").([]any)
		o := jsonx.NewObject()
		o.Set("ok", true)
		o.Set("offset", last[len(last)-1].(*jsonx.Object).Val("update_id").(float64)+1)
		return o, nil
	}}
	rt := New(Config{Fetch: ff.fetch, RT: rec.rt, Gone: errGone, Sleep: noSleep})
	defer rt.Close()
	if err := rt.Start("b1", "1:x", "", float64(0)); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "4 polls", func() bool { return len(ff.all()) >= 4 })
	calls := ff.all()
	want := []string{
		`{"offset":0,"timeout":15,"allowed_updates":["message","callback_query","message_reaction"]}`,
		`{"offset":9,"timeout":15,"allowed_updates":["message","callback_query","message_reaction"]}`,
		`{"offset":9,"timeout":15,"allowed_updates":["message","callback_query","message_reaction"]}`,
		`{"offset":10,"timeout":15,"allowed_updates":["message","callback_query","message_reaction"]}`,
	}
	for i, w := range want {
		c := calls[i]
		if string(c.body) != w || c.method != "POST" || c.mode != "net" || c.url != "https://api.telegram.org/bot1:x/getUpdates" {
			t.Fatalf("poll %d: %+v %s", i, c, c.body)
		}
		if len(c.headers) != 1 || c.headers[0] != (providers.Header{Name: "Content-Type", Value: "application/json"}) {
			t.Fatalf("poll %d headers %+v", i, c.headers)
		}
	}
	got := rec.all()
	if len(got) != 2 || string(jsonx.Marshal(got[0])) != `{"op":"updates","id":"b1","updates":[{"update_id":7,"message":{"text":"a"}},{"update_id":8}]}` {
		t.Fatalf("rt %d %s", len(got), jsonx.Marshal(got[0]))
	}
	rt.Stop("b1")
	if rt.Polling("b1") {
		t.Fatal("still polling")
	}
}

func TestPollBackoff(t *testing.T) {
	if backoff(1) != 5*time.Second || backoff(2) != 10*time.Second || backoff(4) != 40*time.Second || backoff(5) != 60*time.Second || backoff(9) != 60*time.Second {
		t.Fatal("backoff")
	}
	var mu sync.Mutex
	var slept []time.Duration
	var n int
	ff := &fakeFetch{fn: func(ctx context.Context, c call) (*providers.FetchResult, error) {
		mu.Lock()
		n++
		k := n
		mu.Unlock()
		switch k {
		case 1:
			return nil, errors.New("fetch failed")
		case 2:
			return jsonRes(200, `not json`), nil
		case 3:
			return jsonRes(409, `{"ok":false,"description":"Conflict"}`), nil
		case 4:
			return jsonRes(200, `{"ok":true,"result":{}}`), nil
		case 5:
			return jsonRes(200, `{"ok":true,"result":[]}`), nil
		case 6:
			return nil, errors.New("fetch failed")
		}
		<-ctx.Done()
		return nil, ctx.Err()
	}}
	rec := &rtRecorder{fn: func(*jsonx.Object) (*jsonx.Object, error) { return jsonx.NewObject(), nil }}
	rt := New(Config{Fetch: ff.fetch, RT: rec.rt, Sleep: func(ctx context.Context, d time.Duration) {
		mu.Lock()
		slept = append(slept, d)
		mu.Unlock()
	}})
	defer rt.Close()
	rt.Start("b", "1:x", "", float64(3))
	waitFor(t, "7 polls", func() bool { return len(ff.all()) >= 7 })
	mu.Lock()
	defer mu.Unlock()
	want := []time.Duration{5 * time.Second, 10 * time.Second, 20 * time.Second, 40 * time.Second, 5 * time.Second}
	if len(slept) != len(want) {
		t.Fatalf("slept %v", slept)
	}
	for i := range want {
		if slept[i] != want[i] {
			t.Fatalf("slept %v", slept)
		}
	}
}

func TestPollRedeliversAfterFailureAndEndsOnGone(t *testing.T) {
	ff := &fakeFetch{fn: func(ctx context.Context, c call) (*providers.FetchResult, error) {
		return jsonRes(200, `{"ok":true,"result":[{"update_id":1}]}`), nil
	}}
	var k int
	var mu sync.Mutex
	rec := &rtRecorder{fn: func(*jsonx.Object) (*jsonx.Object, error) {
		mu.Lock()
		defer mu.Unlock()
		k++
		if k == 1 {
			return nil, errors.New("connection refused")
		}
		return nil, errGone
	}}
	rt := New(Config{Fetch: ff.fetch, RT: rec.rt, Gone: errGone, Sleep: noSleep})
	defer rt.Close()
	rt.Start("b", "1:x", "", float64(0))
	waitFor(t, "poll end", func() bool { return !rt.Polling("b") })
	if len(rec.all()) != 2 || len(ff.all()) != 2 {
		t.Fatalf("rt %d fetch %d", len(rec.all()), len(ff.all()))
	}
	if string(ff.all()[1].body) != string(ff.all()[0].body) {
		t.Fatal("offset moved without Node")
	}
}

func TestPollDefersToNode(t *testing.T) {
	ff := &fakeFetch{fn: func(context.Context, call) (*providers.FetchResult, error) { return nil, providers.ErrUnportedFetch }}
	rec := &rtRecorder{fn: func(*jsonx.Object) (*jsonx.Object, error) { return jsonx.NewObject(), nil }}
	rt := New(Config{Fetch: ff.fetch, RT: rec.rt, Sleep: noSleep})
	defer rt.Close()
	rt.Start("b", "1:x", "", float64(0))
	waitFor(t, "defer", func() bool { return !rt.Polling("b") && len(rec.all()) == 1 })
	if s := string(jsonx.Marshal(rec.all()[0])); s != `{"op":"defer","id":"b"}` {
		t.Fatal(s)
	}
}

func TestPollStopAbortsInFlight(t *testing.T) {
	inFlight := make(chan struct{}, 4)
	ff := &fakeFetch{fn: func(ctx context.Context, c call) (*providers.FetchResult, error) {
		inFlight <- struct{}{}
		<-ctx.Done()
		return nil, ctx.Err()
	}}
	rec := &rtRecorder{fn: func(*jsonx.Object) (*jsonx.Object, error) { return jsonx.NewObject(), nil }}
	rt := New(Config{Fetch: ff.fetch, RT: rec.rt, Sleep: noSleep})
	rt.Start("b", "1:x", "", float64(0))
	<-inFlight
	// A restart under the same id replaces the old poll.
	rt.Start("b", "2:y", "", float64(5))
	<-inFlight
	if !rt.Polling("b") {
		t.Fatal("not polling")
	}
	rt.Stop("b")
	if rt.Polling("b") {
		t.Fatal("still polling")
	}
	calls := ff.all()
	if len(calls) != 2 || !strings.Contains(calls[1].url, "bot2:y") || !strings.HasPrefix(string(calls[1].body), `{"offset":5,`) {
		t.Fatalf("%+v", calls)
	}
	rt.Close()
	if err := rt.Start("c", "1:x", "", float64(0)); err == nil {
		t.Fatal("start after close")
	}
	if len(rec.all()) != 0 {
		t.Fatal("delivered")
	}
}

func TestServeNode(t *testing.T) {
	ff := &fakeFetch{fn: func(ctx context.Context, c call) (*providers.FetchResult, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}}
	rt := New(Config{Fetch: ff.fetch, RT: (&rtRecorder{fn: func(*jsonx.Object) (*jsonx.Object, error) { return nil, nil }}).rt})
	defer rt.Close()
	post := func(body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		rt.ServeNode(w, httptest.NewRequest("POST", NodeBridgePath, strings.NewReader(body)))
		return w
	}
	if w := post(`{"op":"start","id":"x","token":"1:x"}`); w.Code != 200 || w.Body.String() != `{"ok":true}` {
		t.Fatal(w.Code, w.Body.String())
	}
	waitFor(t, "poll", func() bool { return len(ff.all()) == 1 })
	if !strings.HasPrefix(string(ff.all()[0].body), `{"offset":0,`) {
		t.Fatal(string(ff.all()[0].body))
	}
	if w := post(`{"op":"stop","id":"x"}`); w.Code != 200 || rt.Polling("x") {
		t.Fatal("stop")
	}
	for _, bad := range []string{`[]`, `{"op":"start"}`, `{"op":"x","id":"a"}`, `{"op":"start","id":"a"}`} {
		if w := post(bad); w.Code == 200 {
			t.Fatalf("%s accepted", bad)
		}
	}
}

// --- test-telegram ---

func testTelegramAnswer(t *testing.T, ff *fakeFetch, body string) (string, error) {
	t.Helper()
	rt := New(Config{Fetch: ff.fetch})
	req := httptest.NewRequest("POST", "/api/settings/test-telegram", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	err := rt.testTelegram(w, req, []byte(body), false)
	b, _ := io.ReadAll(w.Result().Body)
	return string(b), err
}

func TestTestTelegram(t *testing.T) {
	me := `{"ok":true,"result":{"id":1,"is_bot":true,"username":"ct_bot"}}`
	route := func(m map[string]func(c call) (*providers.FetchResult, error)) *fakeFetch {
		return &fakeFetch{fn: func(_ context.Context, c call) (*providers.FetchResult, error) {
			for suffix, fn := range m {
				if strings.HasSuffix(strings.SplitN(c.url, "?", 2)[0], suffix) {
					return fn(c)
				}
			}
			return nil, errors.New("fetch failed")
		}}
	}
	ok := func(s string) func(call) (*providers.FetchResult, error) {
		return func(call) (*providers.FetchResult, error) { return jsonRes(200, s), nil }
	}
	for _, tc := range []struct {
		name, body, want string
		fetch          map[string]func(call) (*providers.FetchResult, error)
	}{
		{"no token", `{}`, `{"ok":false,"error":"Bot token is required"}`, nil},
		{"bad token", `{"botToken":"1:x"}`, `{"ok":false,"error":"Unauthorized"}`, map[string]func(call) (*providers.FetchResult, error){"/getMe": func(call) (*providers.FetchResult, error) {
			return jsonRes(401, `{"ok":false,"error_code":401,"description":"Unauthorized"}`), nil
		}}},
		{"null getMe", `{"botToken":"1:x"}`, `{"ok":false,"error":"Cannot read properties of null (reading 'ok')"}`, map[string]func(call) (*providers.FetchResult, error){"/getMe": ok(`null`)}},
		{"no chat", `{"botToken":"1:x"}`, `{"ok":true,"bot":{"id":1,"is_bot":true,"username":"ct_bot"},"sendError":"No chat found. Send /start to the bot first, then try again."}`, map[string]func(call) (*providers.FetchResult, error){"/getMe": ok(me)}},
		{"network", `{"botToken":"1:x"}`, `{"ok":false,"error":"fetch failed"}`, nil},
		{"discover", `{"botToken":"1:x","autoDiscover":true}`, `{"ok":true,"bot":{"id":1,"is_bot":true,"username":"ct_bot"},"messageSent":true}`, map[string]func(call) (*providers.FetchResult, error){
			"/getMe":       ok(me),
			"/getUpdates":  ok(`{"ok":true,"result":[{"message":{"chat":{"id":5,"type":"private"}}},{"message":{"chat":{"id":-9,"type":"group"}}}]}`),
			"/sendMessage": ok(`{"ok":true}`),
		}},
		{"send error", `{"botToken":"1:x","chatId":77}`, `{"ok":true,"bot":{"id":1,"is_bot":true,"username":"ct_bot"},"sendError":"Bad Request: chat not found"}`, map[string]func(call) (*providers.FetchResult, error){
			"/getMe":       ok(me),
			"/sendMessage": ok(`{"ok":false,"description":"Bad Request: chat not found"}`),
		}},
		{"no result", `{"botToken":"1:x","chatId":"5"}`, `{"ok":false,"error":"Cannot read properties of undefined (reading 'username')"}`, map[string]func(call) (*providers.FetchResult, error){"/getMe": ok(`{"ok":true}`)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ff := route(tc.fetch)
			got, err := testTelegramAnswer(t, ff, tc.body)
			if err != nil || got != tc.want {
				t.Fatalf("got %s (%v)\nwant %s", got, err, tc.want)
			}
			for _, c := range ff.all() {
				if c.mode != "net" {
					t.Fatalf("mode %s", c.mode)
				}
				if strings.HasSuffix(c.url, "/sendMessage") {
					wantChat := `5`
					if strings.Contains(tc.body, "77") {
						wantChat = `77`
					} else {
						wantChat = `"5"`
					}
					if string(c.body) != `{"chat_id":`+wantChat+`,"text":"✅ Alma test — @ct_bot is working!"}` || c.method != "POST" {
						t.Fatalf("send %s %s", c.method, c.body)
					}
				}
				if strings.Contains(c.url, "/getUpdates") && !strings.HasSuffix(c.url, "/getUpdates?limit=10&timeout=0") {
					t.Fatal(c.url)
				}
			}
		})
	}
}

func TestTestTelegramDefers(t *testing.T) {
	for _, tc := range []struct {
		body  string
		fetch func(context.Context, call) (*providers.FetchResult, error)
	}{
		{`[]`, nil},
		{`{"botToken":5}`, nil},
		{`{"botToken":"1:x"}`, func(context.Context, call) (*providers.FetchResult, error) { return nil, providers.ErrUnportedFetch }},
		{`{"botToken":"1:x"}`, func(context.Context, call) (*providers.FetchResult, error) { return jsonRes(502, "<html>"), nil }},
	} {
		ff := &fakeFetch{fn: tc.fetch}
		if _, err := testTelegramAnswer(t, ff, tc.body); err == nil {
			t.Fatalf("%s did not defer", tc.body)
		}
	}
}

func TestTestTelegramTimeout(t *testing.T) {
	if testTimeout != 10*time.Second {
		t.Fatal(testTimeout)
	}
	ff := &fakeFetch{fn: func(context.Context, call) (*providers.FetchResult, error) { return nil, context.DeadlineExceeded }}
	got, _ := testTelegramAnswer(t, ff, `{"botToken":"1:x"}`)
	if got != `{"ok":false,"error":"The operation was aborted due to timeout"}` {
		t.Fatal(got)
	}
}

func TestDiscoverPrivateChat(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want string
	}{
		{`{"ok":true,"result":[{"message":{"chat":{"id":1,"type":"private"}}},{"message":{"chat":{"id":2,"type":"private"}}}]}`, "2"},
		{`{"ok":true,"result":[{"message":{"chat":{"id":1,"type":"private"}}},null]}`, ""},
		{`{"ok":true,"result":[{"message":{"chat":{"id":1,"type":"private"}}},{"callback_query":{}}]}`, "1"},
		{`{"ok":true,"result":{"length":1,"0":{"message":{"chat":{"type":"private"}}}}}`, "undefined"},
		{`{"ok":true,"result":"ab"}`, ""},
		{`{"ok":false,"result":[{"message":{"chat":{"id":1,"type":"private"}}}]}`, ""},
		{`null`, ""},
	} {
		v, _ := jsonx.Parse([]byte(tc.in))
		got, _ := discoverPrivateChat(v)
		if got != tc.want {
			t.Fatalf("%s: %q", tc.in, got)
		}
	}
}

// --- detect-telegram-users ---

func TestDetectUsers(t *testing.T) {
	dir := t.TempDir()
	write := func(p, s string) {
		p = filepath.Join(dir, p)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("people/bob.md", "---\nname: Bob\ntelegram_id: \"42\"\nusername: \" bobby \"\n---\n")
	write("people/alice.md", "display_name: \"Alice A\"\ntelegram_id:\t7\n")
	write("people/anon.md.md", "telegram_id: 9\n")
	write("people/dup.md", "telegram_id: 42\nname: Other\n")
	write("people/notes.txt", "telegram_id: 1\n")
	write("groups/telegram-state.json", `{"groupHistory":{"-1":[{"userId":"42","from":"X"},{"userId":"100","from":"Carol","username":"c"},{"userId":"101","isBot":true},{"userId":200},{"from":"nobody"}],"-2":5,"-3":[{"userId":"300"}]}}`)
	write("chats/555_dm.log", "")
	write("chats/100_dm.log", "")
	write("chats/abc_dm.log", "")
	got, err := detectUsers(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"id":"7","firstName":"Alice A"},{"id":"9","firstName":"anon.md"},{"id":"42","firstName":"Bob","username":"bobby"},{"id":"100","firstName":"Carol","username":"c"},{"id":200,"firstName":200},{"id":"555","firstName":"Chat 555"}]`
	if s := string(jsonx.Marshal(got)); s != want {
		t.Fatalf("got  %s\nwant %s", s, want)
	}
	empty, err := detectUsers(filepath.Join(dir, "none"))
	if err != nil || string(jsonx.Marshal(empty)) != `[]` {
		t.Fatal(empty, err)
	}
	// A directory Node cannot read as a file is Node's to report.
	os.MkdirAll(filepath.Join(dir, "people", "x.md"), 0o755)
	if _, err := detectUsers(dir); err == nil {
		t.Fatal("no error for a directory named .md")
	}
}

// A bot whose brain is Go's: the updates Claim takes go to Node as claim
// (offset and seen set only), and Handle runs those Node reports fresh, in
// order; a bot without a brain is never asked.
func TestPollClaimsForTheGoBrain(t *testing.T) {
	var n int
	var mu sync.Mutex
	ff := &fakeFetch{fn: func(ctx context.Context, c call) (*providers.FetchResult, error) {
		mu.Lock()
		n++
		k := n
		mu.Unlock()
		if k == 1 {
			return jsonRes(200, `{"ok":true,"result":[{"update_id":5,"callback_query":{"id":"a"}},{"update_id":6,"message":{"text":"m"}},{"update_id":7,"callback_query":{"id":"b"}},{"update_id":8,"callback_query":{"id":"c"}}]}`), nil
		}
		<-ctx.Done()
		return nil, ctx.Err()
	}}
	rec := &rtRecorder{fn: func(b *jsonx.Object) (*jsonx.Object, error) {
		v, _ := jsonx.Parse([]byte(`{"ok":true,"offset":9,"go":[5,8]}`))
		o, _ := jsonx.AsObject(v)
		return o, nil
	}}
	var handled []string
	var brains []string
	rt := New(Config{Fetch: ff.fetch, RT: rec.rt, Gone: errGone, Sleep: noSleep,
		Claim: func(brain string, u any) bool {
			mu.Lock()
			brains = append(brains, brain)
			mu.Unlock()
			return authbase.Truthy(authbase.Opt(u, "callback_query"))
		},
		Handle: func(brain string, u any) {
			mu.Lock()
			handled = append(handled, brain+":"+authbase.String(authbase.Opt(authbase.Opt(u, "callback_query"), "id")))
			mu.Unlock()
		},
	})
	defer rt.Close()
	if err := rt.Start("b1", "1:x", "brain-1", float64(0)); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "2 polls", func() bool { return len(ff.all()) >= 2 })
	waitFor(t, "handled", func() bool { mu.Lock(); defer mu.Unlock(); return len(handled) == 2 })
	got := rec.all()
	if len(got) != 1 || !strings.Contains(string(jsonx.Marshal(got[0])), `"claim":[5,7,8]`) {
		t.Fatalf("rt %s", jsonx.Marshal(got[0]))
	}
	mu.Lock()
	if strings.Join(handled, ",") != "brain-1:a,brain-1:c" || len(brains) != 4 || brains[0] != "brain-1" {
		t.Fatalf("handled %v brains %v", handled, brains)
	}
	mu.Unlock()
	if body := string(ff.all()[1].body); !strings.Contains(body, `"offset":9`) {
		t.Fatalf("offset %s", body)
	}

	// No brain: no claim, Claim not asked.
	rt2 := New(Config{Fetch: (&fakeFetch{fn: func(ctx context.Context, c call) (*providers.FetchResult, error) {
		return jsonRes(200, `{"ok":true,"result":[{"update_id":1,"callback_query":{"id":"a"}}]}`), nil
	}}).fetch, RT: (&rtRecorder{fn: func(b *jsonx.Object) (*jsonx.Object, error) {
		if _, has := b.Get("claim"); has {
			t.Error("claim without a brain")
		}
		return nil, errGone
	}}).rt, Gone: errGone, Sleep: noSleep, Claim: func(string, any) bool { t.Error("asked"); return true }})
	defer rt2.Close()
	rt2.Start("b2", "1:x", "", float64(0))
	waitFor(t, "gone", func() bool { return !rt2.Polling("b2") })
}
