package weixin

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/authbase"
	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// ilink is a fake ilinkai.weixin.qq.com: a scripted list of QR status
// answers and QR fetches.
type ilink struct {
	mu       sync.Mutex
	qrs      []string // get_bot_qrcode answers, in turn (the last repeats)
	statuses []string // get_qrcode_status answers, in turn (the last repeats)
	hits     []*http.Request
}

func (f *ilink) next(list *[]string) string {
	s := (*list)[0]
	if len(*list) > 1 {
		*list = (*list)[1:]
	}
	return s
}

func (f *ilink) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.hits = append(f.hits, r)
	var body string
	switch r.URL.Path {
	case "/ilinkai.weixin.qq.com/ilink/bot/get_bot_qrcode":
		body = f.next(&f.qrs)
	case "/ilinkai.weixin.qq.com/ilink/bot/get_qrcode_status":
		body = f.next(&f.statuses)
	default:
		body = "404:{}"
	}
	f.mu.Unlock()
	status := 200
	if i := strings.Index(body, ":"); i == 3 {
		status, _ = strconv.Atoi(body[:3])
		body = body[4:]
	}
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body))
}

type node struct {
	mu       sync.Mutex
	ops      []string
	loggedIn bool
}

func (n *node) op(_ context.Context, b []byte) ([]byte, error) {
	v, _ := jsonx.Parse(b)
	o, _ := jsonx.AsObject(v)
	name, _ := o.Val("op").(string)
	n.mu.Lock()
	defer n.mu.Unlock()
	n.ops = append(n.ops, name)
	switch name {
	case "prepare":
		return []byte(`{"loggedIn":` + strconv.FormatBool(n.loggedIn) + `}`), nil
	case "start":
		n.loggedIn = true
	case "logout":
		n.loggedIn = false
		return []byte(`{"bot":true}`), nil
	}
	return []byte(`{}`), nil
}

func (n *node) opList() string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return strings.Join(n.ops, ",")
}

func setup(t *testing.T, f *ilink) (*router.Registry, *Service, *node) {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	t.Setenv(authbase.Env, srv.URL)
	n := &node{}
	s := &Service{DataDir: t.TempDir(), Node: n.op, NodeUp: func() bool { return true }, PollInterval: 10 * time.Millisecond}
	reg := router.New("")
	s.Register(reg)
	return reg, s, n
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestLogin(t *testing.T) {
	f := &ilink{
		qrs:      []string{`{"ret":0,"qrcode":"tok 1","qrcode_img_content":"https://liteapp.weixin.qq.com/q/one"}`, `{"ret":0,"qrcode":"tok2","qrcode_img_content":"https://liteapp.weixin.qq.com/q/two"}`},
		statuses: []string{`{"status":"wait"}`, `{"status":"expired"}`, `{"status":"scaned"}`, `{"status":"confirmed","bot_token":"bt","ilink_bot_id":"b@im.bot","ilink_user_id":"u@im.wechat"}`},
	}
	reg, s, n := setup(t, f)
	o := routetest.Obj(t, reg, "GET", "/api/weixin/qrcode", "", 200)
	q, _ := o.Val("qrcode").(string)
	if !strings.HasPrefix(q, "data:image/png;base64,") || o.Val("expired") != false || o.Val("loggedIn") != false {
		t.Fatalf("qrcode %.60s", jsonx.MarshalString(o))
	}
	creds := filepath.Join(s.DataDir, "weixin-state", "credentials.json")
	waitFor(t, func() bool { return strings.Contains(n.opList(), "start") })
	b, err := os.ReadFile(creds)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != "{\n  \"bot_token\": \"bt\",\n  \"base_url\": \"https://ilinkai.weixin.qq.com\",\n  \"bot_id\": \"b@im.bot\",\n  \"user_id\": \"u@im.wechat\"\n}" {
		t.Fatalf("credentials %s", b)
	}
	if st, _ := os.Stat(creds); runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", st.Mode())
	}
	f.mu.Lock()
	var polls []string
	for _, r := range f.hits {
		if strings.HasSuffix(r.URL.Path, "get_qrcode_status") {
			polls = append(polls, r.URL.RawQuery)
			if r.Header.Get("iLink-App-ClientVersion") != "1" {
				t.Errorf("no client version header")
			}
		}
		uin, err := base64.StdEncoding.DecodeString(r.Header.Get("X-WECHAT-UIN"))
		if _, perr := strconv.ParseUint(string(uin), 10, 32); err != nil || perr != nil {
			t.Errorf("uin %q", r.Header.Get("X-WECHAT-UIN"))
		}
	}
	f.mu.Unlock()
	// The expiry fetched a new QR, and the polls after it use its token.
	if strings.Join(polls, " ") != "qrcode=tok%201 qrcode=tok%201 qrcode=tok2 qrcode=tok2" {
		t.Fatalf("polls %v", polls)
	}
	if n.opList() != "prepare,start" {
		t.Fatalf("ops %s", n.opList())
	}
	// Logged in now.
	if o := routetest.Obj(t, reg, "GET", "/api/weixin/qrcode", "", 200); jsonx.MarshalString(o) != `{"qrcode":null,"expired":false,"loggedIn":true}` {
		t.Fatalf("logged in %s", jsonx.MarshalString(o))
	}
	// Logout: the bot forgets, Go removes the files.
	if err := os.WriteFile(filepath.Join(s.DataDir, "weixin-state", "cursor.json"), []byte(`{"cursor":"c"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.DataDir, "weixin-state", "context-tokens.json"), []byte(`{"u":"ctx"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if o := routetest.Obj(t, reg, "POST", "/api/weixin/logout", "", 200); jsonx.MarshalString(o) != `{"ok":true}` {
		t.Fatalf("logout %s", jsonx.MarshalString(o))
	}
	for _, p := range []string{creds, filepath.Join(s.DataDir, "weixin-state", "cursor.json"), filepath.Join(s.DataDir, "weixin-state", "context-tokens.json")} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("%s survived", p)
		}
	}
}

func TestLoginFailures(t *testing.T) {
	f := &ilink{qrs: []string{`{"ret":-14}`}, statuses: []string{`{"status":"wait"}`}}
	reg, s, n := setup(t, f)
	if routetest.Obj(t, reg, "GET", "/api/weixin/qrcode", "", 500).Val("error") != "QR fetch ret=-14" {
		t.Fatal("ret")
	}
	f.qrs = []string{`{}`}
	if routetest.Obj(t, reg, "GET", "/api/weixin/qrcode", "", 500).Val("error") != "QR fetch ret=undefined" {
		t.Fatal("ret undefined")
	}
	f.qrs = []string{`503:busy`}
	if routetest.Obj(t, reg, "GET", "/api/weixin/qrcode", "", 500).Val("error") != "HTTP 503: busy" {
		t.Fatal("http")
	}
	// A failed fetch leaves no login in progress.
	if s.inProgress || !s.qrExpired {
		t.Fatalf("state %v %v", s.inProgress, s.qrExpired)
	}

	// Three status failures in a row end the login as expired.
	f.qrs = []string{`{"ret":0,"qrcode":"t","qrcode_img_content":"https://liteapp.weixin.qq.com/q/x"}`}
	f.statuses = []string{`500:oops`}
	routetest.Obj(t, reg, "GET", "/api/weixin/qrcode", "", 200)
	waitFor(t, func() bool { s.mu.Lock(); defer s.mu.Unlock(); return !s.inProgress })
	s.mu.Lock()
	expired := s.qrExpired
	s.mu.Unlock()
	if !expired {
		t.Fatal("not expired")
	}

	// An expiry whose QR refetch fails gives up.
	f.qrs = []string{`{"ret":0,"qrcode":"t","qrcode_img_content":"https://liteapp.weixin.qq.com/q/x"}`, `502:down`}
	f.statuses = []string{`{"status":"expired"}`}
	o := routetest.Obj(t, reg, "GET", "/api/weixin/qrcode", "", 200)
	if !strings.HasPrefix(jsonx.ToString(o.Val("qrcode")), "data:image/png") {
		t.Fatal("no qr")
	}
	waitFor(t, func() bool { s.mu.Lock(); defer s.mu.Unlock(); return !s.inProgress })
	if strings.Contains(n.opList(), "start") {
		t.Fatal("started")
	}
	// A login in progress answers its QR without a new fetch... and with no
	// QR captured (refetch failed): expired.
	s.mu.Lock()
	s.inProgress, s.qrURL = true, nil
	s.mu.Unlock()
	if o := routetest.Obj(t, reg, "GET", "/api/weixin/qrcode", "", 200); jsonx.MarshalString(o) != `{"qrcode":null,"expired":true,"loggedIn":false}` {
		t.Fatalf("in progress %s", jsonx.MarshalString(o))
	}

	// Node down: qrcode is Node's, logout is a no-op.
	s.NodeUp = func() bool { return false }
	if _, err := routetest.Do(t, reg, "GET", "/api/weixin/qrcode", ""); err != httpx.ErrDefer {
		t.Fatalf("err %v", err)
	}
	routetest.Obj(t, reg, "POST", "/api/weixin/logout", "", 200)
}

func TestEncodeURIComponent(t *testing.T) {
	if got := encodeURIComponent("a b/c?d=é~*'()"); got != "a%20b%2Fc%3Fd%3D%C3%A9~*'()" {
		t.Fatal(got)
	}
}

type fakeBot struct {
	mu       sync.Mutex
	calls    []string
	loggedIn bool
}

func (b *fakeBot) log(c string) { b.mu.Lock(); b.calls = append(b.calls, c); b.mu.Unlock() }
func (b *fakeBot) list() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return strings.Join(b.calls, ",")
}
func (b *fakeBot) Prepare() bool {
	b.log("prepare")
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.loggedIn
}
func (b *fakeBot) Adopt() {
	b.log("adopt")
	b.mu.Lock()
	b.loggedIn = true
	b.mu.Unlock()
}
func (b *fakeBot) Logout() bool          { b.log("logout"); return true }
func (b *fakeBot) Status() *jsonx.Object { return jsonx.NewObject() }

// With the bot in Go and the lazy Node idle, the QR answers without Node;
// the confirmed scan wakes Node for 'start', and logout is the bot's.
func TestLoginIdle(t *testing.T) {
	f := &ilink{
		qrs:      []string{`{"ret":0,"qrcode":"tok","qrcode_img_content":"https://liteapp.weixin.qq.com/q/one"}`},
		statuses: []string{`{"status":"wait"}`, `{"status":"confirmed","bot_token":"bt","ilink_bot_id":"b@im.bot","ilink_user_id":"u@im.wechat"}`},
	}
	reg, s, n := setup(t, f)
	bot := &fakeBot{}
	var mu sync.Mutex
	up, woke := false, 0
	s.Bot = bot
	s.NodeUp = func() bool { mu.Lock(); defer mu.Unlock(); return up }
	s.Idle = func() bool { mu.Lock(); defer mu.Unlock(); return !up && woke == 0 }
	s.Wake = func(context.Context) error {
		mu.Lock()
		defer mu.Unlock()
		woke++
		up = true
		return nil
	}
	o := routetest.Obj(t, reg, "GET", "/api/weixin/qrcode", "", 200)
	if q, _ := o.Val("qrcode").(string); !strings.HasPrefix(q, "data:image/png;base64,") || o.Val("loggedIn") != false {
		t.Fatalf("qrcode %.60s", jsonx.MarshalString(o))
	}
	if n.opList() != "" {
		t.Fatalf("idle qrcode reached Node: %s", n.opList())
	}
	waitFor(t, func() bool { return strings.Contains(bot.list(), "adopt") })
	mu.Lock()
	w := woke
	mu.Unlock()
	if w != 1 || n.opList() != "start" || bot.list() != "prepare,adopt" {
		t.Fatalf("woke %d ops %q bot %q", w, n.opList(), bot.list())
	}
	// Node up now: the ops are Node's again, the answers the bot's.
	if o := routetest.Obj(t, reg, "GET", "/api/weixin/qrcode", "", 200); jsonx.MarshalString(o) != `{"qrcode":null,"expired":false,"loggedIn":true}` {
		t.Fatalf("logged in %s", jsonx.MarshalString(o))
	}
	if n.opList() != "start,prepare" {
		t.Fatalf("ops %s", n.opList())
	}
	// Idle again (a fresh child): logout is the bot's, files removed.
	mu.Lock()
	up, woke = false, 0
	mu.Unlock()
	creds := filepath.Join(s.DataDir, "weixin-state", "credentials.json")
	routetest.Obj(t, reg, "POST", "/api/weixin/logout", "", 200)
	if _, err := os.Stat(creds); !os.IsNotExist(err) {
		t.Fatal("credentials survived an idle logout")
	}
	if !strings.HasSuffix(bot.list(), ",logout") || n.opList() != "start,prepare" {
		t.Fatalf("logout bot %q ops %q", bot.list(), n.opList())
	}
	// No Wake (not lazy) and Node down: qrcode is Node's, as before.
	s.Wake = nil
	if _, err := routetest.Do(t, reg, "GET", "/api/weixin/qrcode", ""); err != httpx.ErrDefer {
		t.Fatalf("err %v", err)
	}
}
