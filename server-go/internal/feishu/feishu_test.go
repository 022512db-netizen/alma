package feishu

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

const schema = `
CREATE TABLE channel_mappings (id TEXT PRIMARY KEY, platform TEXT NOT NULL, external_chat_id TEXT NOT NULL,
 external_user_id TEXT NOT NULL, thread_id TEXT NOT NULL, is_active INTEGER DEFAULT 1, created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
INSERT INTO channel_mappings VALUES ('1', 'lark', 'oc_l', 'u', 't', 1, 'x', 'x');
`

// node is a fake Node: the ops it was sent and the bridges it reports.
type node struct {
	mu      sync.Mutex
	ops     []*jsonx.Object
	bridges string
	fail    bool
}

func (n *node) op(_ context.Context, body []byte) ([]byte, error) {
	v, err := jsonx.Parse(body)
	if err != nil {
		return nil, err
	}
	o, _ := jsonx.AsObject(v)
	n.mu.Lock()
	defer n.mu.Unlock()
	n.ops = append(n.ops, o)
	if n.fail {
		return nil, errors.New("node down")
	}
	switch o.Val("op") {
	case "env":
		return []byte(`{"resourcesPath":"","cwd":""}`), nil
	case "bridges":
		return []byte(n.bridges), nil
	}
	return []byte(`{}`), nil
}

func (n *node) named(name string) []*jsonx.Object {
	n.mu.Lock()
	defer n.mu.Unlock()
	var out []*jsonx.Object
	for _, o := range n.ops {
		if o.Val("op") == name {
			out = append(out, o)
		}
	}
	return out
}

type fixture struct {
	reg   *router.Registry
	svc   *Service
	node  *node
	state string // the fake lark-cli's state dir
}

func setup(t *testing.T) *fixture {
	t.Helper()
	if runtime.GOOS == "windows" {
		// The fake lark-cli is a sh script, and Windows looks for
		// lark-cli.exe: without it CLI.install would fetch the real one.
		t.Skip("the fake lark-cli is a sh script")
	}
	dir := t.TempDir()
	res := filepath.Join(dir, "res")
	if err := os.MkdirAll(filepath.Join(res, "lark-cli"), 0o755); err != nil {
		t.Fatal(err)
	}
	script, err := os.ReadFile("testdata/lark-cli")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(res, "lark-cli", "lark-cli"), script, 0o755); err != nil {
		t.Fatal(err)
	}
	state := filepath.Join(dir, "state")
	t.Setenv("LARK_FAKE_DIR", state)
	n := &node{bridges: `{"feishu":{"bot":true,"profileArgs":["--profile","alma-feishu"]},"lark":null}`}
	db := routetest.DB(t, schema)
	cli := &CLI{Home: dir, Env: func(context.Context) (string, string, error) { return res, "", nil },
		// No test may reach npm, GitHub or npmmirror: a missing fake must
		// fail the install, never download the real CLI.
		RegistryURL: "http://127.0.0.1:9/registry",
		ReleaseURLs: func(string, string) []string { return []string{"http://127.0.0.1:9/release"} },
		HTTP:        &http.Client{Transport: refuseAll{}},
	}
	svc := New(func() *sql.DB { return db }, n.op, func() bool { return true }, cli)
	for _, m := range svc.managers {
		m.PollInterval = 20 * time.Millisecond
	}
	reg := router.New("")
	svc.Register(reg)
	return &fixture{reg: reg, svc: svc, node: n, state: state}
}

func (f *fixture) touch(t *testing.T, name string) {
	t.Helper()
	if err := os.MkdirAll(f.state, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.state, name), nil, 0o644); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) calls(t *testing.T) []string {
	t.Helper()
	b, _ := os.ReadFile(filepath.Join(f.state, "log"))
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

func (f *fixture) waitPhase(t *testing.T, brand, phase, purpose string) *jsonx.Object {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		st := routetest.Obj(t, f.reg, "GET", "/api/feishu/connect/state?brand="+brand, "", 200)
		if st.Val("phase") == phase && (purpose == "" || st.Val("scanPurpose") == purpose) {
			return st
		}
		if time.Now().After(deadline) {
			t.Fatalf("phase %v (%v), want %s", st.Val("phase"), jsonx.MarshalString(st), phase)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestConnectFlow(t *testing.T) {
	f := setup(t)
	st := routetest.Obj(t, f.reg, "GET", "/api/feishu/connect/state", "", 200)
	if got := strings.Join(st.Keys(), ","); got != "phase,brand,verificationUrl,qrDataUrl,scanPurpose,error,configured,appInfo,cliVersion,cliPath" {
		t.Fatalf("keys %s", got)
	}
	if st.Val("phase") != "idle" || st.Val("configured") != false || st.Val("brand") != "feishu" {
		t.Fatalf("idle state %s", jsonx.MarshalString(st))
	}
	routetest.Obj(t, f.reg, "POST", "/api/feishu/connect/start", `{}`, 200)
	st = f.waitPhase(t, "feishu", "pending_scan", "app")
	for st.Val("qrDataUrl") == nil {
		time.Sleep(20 * time.Millisecond)
		st = f.waitPhase(t, "feishu", "pending_scan", "app")
	}
	if st.Val("verificationUrl") != "https://open.feishu.cn/page/cli?code=app-feishu" {
		t.Fatalf("url %v", st.Val("verificationUrl"))
	}
	if q, _ := st.Val("qrDataUrl").(string); !strings.HasPrefix(q, "data:image/png;base64,") {
		t.Fatalf("qr %.40s", q)
	}
	// A second start while the scan is pending answers the same flow.
	again := routetest.Obj(t, f.reg, "POST", "/api/feishu/connect/start", `{}`, 200)
	if again.Val("phase") != "pending_scan" {
		t.Fatalf("again %v", again.Val("phase"))
	}
	f.touch(t, "scan")
	st = f.waitPhase(t, "feishu", "pending_scan", "user")
	if st.Val("verificationUrl") != "https://accounts.feishu.cn/oauth/device?user_code=U1" {
		t.Fatalf("user url %v", st.Val("verificationUrl"))
	}
	f.touch(t, "user-scan")
	st = f.waitPhase(t, "feishu", "connected", "")
	if st.Val("configured") != true || st.Val("cliVersion") != "1.0.51" {
		t.Fatalf("connected %s", jsonx.MarshalString(st))
	}
	if info, _ := jsonx.AsObject(st.Val("appInfo")); info == nil || info.Val("appName") != "Alma Test" {
		t.Fatalf("appInfo %v", st.Val("appInfo"))
	}
	deadline := time.Now().Add(5 * time.Second)
	for len(f.node.named("connected")) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if c := f.node.named("connected"); len(c) != 1 || c[0].Val("brand") != "feishu" {
		t.Fatalf("connected ops %d", len(c))
	}
	joined := strings.Join(f.calls(t), "\n")
	for _, want := range []string{"|config init --new --brand feishu --name alma-feishu", "|--profile alma-feishu auth login --no-wait --json --domain drive,docs,sheets,wiki", "|--profile alma-feishu auth login --device-code dev-1"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("no %q in\n%s", want, joined)
		}
	}

	// Disconnect stops the bridge first, then removes the profile.
	routetest.Obj(t, f.reg, "POST", "/api/feishu/disconnect", `{}`, 200)
	if s := f.node.named("stop"); len(s) != 1 || s[0].Val("brand") != "feishu" {
		t.Fatalf("stop ops %d", len(s))
	}
	st = routetest.Obj(t, f.reg, "GET", "/api/feishu/connect/state", "", 200)
	if st.Val("phase") != "idle" || st.Val("configured") != false {
		t.Fatalf("after disconnect %s", jsonx.MarshalString(st))
	}
	joined = strings.Join(f.calls(t), "\n")
	if !strings.Contains(joined, "|--profile alma-feishu auth logout") || !strings.Contains(joined, "|profile remove alma-feishu") {
		t.Fatalf("disconnect calls\n%s", joined)
	}
}

func TestConnectFailAndCancel(t *testing.T) {
	f := setup(t)
	f.touch(t, "init-fails")
	routetest.Obj(t, f.reg, "POST", "/api/feishu/connect/start", `{"brand":"lark"}`, 200)
	f.waitPhase(t, "lark", "pending_scan", "app")
	f.touch(t, "scan")
	st := f.waitPhase(t, "lark", "error", "")
	if st.Val("error") != "line one line two Error: app creation denied" || st.Val("brand") != "lark" {
		t.Fatalf("error state %s", jsonx.MarshalString(st))
	}
	// The other brand is untouched.
	if routetest.Obj(t, f.reg, "GET", "/api/feishu/connect/state", "", 200).Val("phase") != "idle" {
		t.Fatal("feishu moved")
	}
	routetest.Obj(t, f.reg, "POST", "/api/feishu/connect/cancel", `{"brand":"lark"}`, 200)
	if st := routetest.Obj(t, f.reg, "GET", "/api/feishu/connect/state?brand=lark", "", 200); st.Val("phase") != "idle" || st.Val("error") != nil {
		t.Fatalf("after cancel %s", jsonx.MarshalString(st))
	}
	// qs arrays are Node's.
	if _, err := routetest.Do(t, f.reg, "GET", "/api/feishu/connect/state?brand[]=lark", ""); err != httpx.ErrDefer {
		t.Fatalf("brand[] err %v", err)
	}
	// brand=lark&brand=lark is an array: feishu.
	if st := routetest.Obj(t, f.reg, "GET", "/api/feishu/connect/state?brand=lark&brand=lark", "", 200); st.Val("brand") != "feishu" {
		t.Fatalf("array brand %v", st.Val("brand"))
	}
}

func TestSend(t *testing.T) {
	f := setup(t)
	o := routetest.Obj(t, f.reg, "POST", "/api/feishu/chats/oc_1/send", `{"message":"hello"}`, 200)
	if jsonx.MarshalString(o) != `{"ok":true,"messageId":"om_1"}` {
		t.Fatalf("send %s", jsonx.MarshalString(o))
	}
	calls := f.calls(t)
	want := `|--profile alma-feishu api POST /open-apis/im/v1/messages --as bot --params {"receive_id_type":"chat_id"} --data {"receive_id":"oc_1","msg_type":"text","content":"{\"text\":\"hello\"}"}`
	if !strings.HasSuffix(calls[len(calls)-1], want) {
		t.Fatalf("call %s", calls[len(calls)-1])
	}
	done := f.node.named("done")
	if len(done) != 1 || jsonx.MarshalString(done[0]) != `{"op":"done","brand":"feishu","records":[{"kind":"reply","chatId":"oc_1","text":"hello","messageId":"om_1"}]}` {
		t.Fatalf("done %v", done)
	}

	// A long message goes in chunks, cut at a newline past half the limit.
	long := strings.Repeat("a", 15000) + "\n" + strings.Repeat("b", 10000)
	o = routetest.Obj(t, f.reg, "POST", "/api/feishu/chats/oc_1/send", jsonx.MarshalString(map[string]any{"message": long}), 200)
	if o.Val("messageId") != "om_3" {
		t.Fatalf("long %s", jsonx.MarshalString(o))
	}
	chunks, _ := splitText(long, false)
	if len(chunks) != 2 || len(chunks[0]) != 15000 || chunks[1][0] != '\n' {
		t.Fatalf("chunks %d", len(chunks))
	}
	// No newline: a hard cut at 20000; a whitespace-only tail is dropped.
	chunks, _ = splitText(strings.Repeat("x", 20000)+"   ", false)
	if len(chunks) != 1 {
		t.Fatalf("tail chunks %d", len(chunks))
	}
	// A cut through a surrogate pair is Node's.
	if _, ok := splitText(strings.Repeat("x", 19999)+"😀"+strings.Repeat("y", 10), false); ok {
		t.Fatal("surrogate cut")
	}

	// The chat's mapping picks lark, which has no bridge.
	routetest.Obj(t, f.reg, "POST", "/api/feishu/chats/oc_l/send", `{"message":"x"}`, 400)
	if routetest.Obj(t, f.reg, "POST", "/api/feishu/chats/oc_1/send", `{"message":"x","brand":"lark"}`, 400).Val("error") != "Feishu bot not active" {
		t.Fatal("lark inactive")
	}
	if routetest.Obj(t, f.reg, "POST", "/api/feishu/chats/oc_1/send", `{}`, 400).Val("error") != "Message required" {
		t.Fatal("no message")
	}
	for _, b := range []string{`{"message":5}`, `[1]`, `{"message":"\ud800"}`} {
		if _, err := routetest.Do(t, f.reg, "POST", "/api/feishu/chats/oc_1/send", b); err != httpx.ErrDefer {
			t.Fatalf("%s err %v", b, err)
		}
	}

	// The API refuses: no id, no bookkeeping.
	f.touch(t, "api-fails")
	before := len(f.node.named("done"))
	if o := routetest.Obj(t, f.reg, "POST", "/api/feishu/chats/oc_1/send", `{"message":"y"}`, 200); jsonx.MarshalString(o) != `{"ok":true,"messageId":null}` {
		t.Fatalf("fail %s", jsonx.MarshalString(o))
	}
	if len(f.node.named("done")) != before {
		t.Fatal("bookkeeping after a failure")
	}

	// A bridge without a bot.
	f.node.bridges = `{"feishu":{"bot":false},"lark":null}`
	if o := routetest.Obj(t, f.reg, "POST", "/api/feishu/chats/oc_1/send", `{"message":"y"}`, 200); jsonx.MarshalString(o) != `{"ok":true,"messageId":null}` {
		t.Fatalf("no bot %s", jsonx.MarshalString(o))
	}
	// Node can't be asked: Node's.
	f.node.fail = true
	if _, err := routetest.Do(t, f.reg, "POST", "/api/feishu/chats/oc_1/send", `{"message":"y"}`); err != httpx.ErrDefer {
		t.Fatalf("node down err %v", err)
	}
	// Node not running: no bridges.
	f.node.fail = false
	f.svc.NodeUp = func() bool { return false }
	routetest.Obj(t, f.reg, "POST", "/api/feishu/chats/oc_1/send", `{"message":"y"}`, 400)
}

func TestMediaAndReaction(t *testing.T) {
	f := setup(t)
	dir, err := filepath.EvalSymlinks(t.TempDir()) // the script's pwd
	if err != nil {
		t.Fatal(err)
	}
	photo := filepath.Join(dir, "cat.png")
	o := routetest.Obj(t, f.reg, "POST", "/api/feishu/send-photo", jsonx.MarshalString(map[string]any{"chatId": "oc_1", "filePath": photo, "caption": "look"}), 200)
	if jsonx.MarshalString(o) != `{"ok":true,"messageId":"om_media"}` {
		t.Fatalf("photo %s", jsonx.MarshalString(o))
	}
	calls := f.calls(t)
	if calls[0] != dir+"|--profile alma-feishu im +messages-send --chat-id oc_1 --image cat.png --as bot" {
		t.Fatalf("photo call %s", calls[0])
	}
	done := f.node.named("done")
	if len(done) != 1 || jsonx.MarshalString(done[0].Val("records")) != `[{"kind":"reply","chatId":"oc_1","text":"look","messageId":"om_1"},{"kind":"history","chatId":"oc_1","text":"look"}]` {
		t.Fatalf("photo done %v", jsonx.MarshalString(done[0]))
	}
	file := filepath.Join(dir, "a.pdf")
	routetest.Obj(t, f.reg, "POST", "/api/feishu/send-file", jsonx.MarshalString(map[string]any{"chatId": "oc_1", "filePath": file}), 200)
	if r := jsonx.MarshalString(f.node.named("done")[1].Val("records")); r != `[{"kind":"history","chatId":"oc_1","text":"[file: a.pdf]"}]` {
		t.Fatalf("file done %s", r)
	}
	// A file that fails to upload falls back to a text message naming it.
	f.touch(t, "media-fails")
	o = routetest.Obj(t, f.reg, "POST", "/api/feishu/send-file", jsonx.MarshalString(map[string]any{"chatId": "oc_1", "filePath": file, "caption": "doc"}), 200)
	if jsonx.MarshalString(o) != `{"ok":true,"messageId":"om_2"}` {
		t.Fatalf("fallback %s", jsonx.MarshalString(o))
	}
	if r := jsonx.MarshalString(f.node.named("done")[2].Val("records")); r != `[{"kind":"reply","chatId":"oc_1","text":"doc\n📎 a.pdf","messageId":"om_2"}]` {
		t.Fatalf("fallback done %s", r)
	}
	// A photo that fails: nothing sent.
	o = routetest.Obj(t, f.reg, "POST", "/api/feishu/send-photo", jsonx.MarshalString(map[string]any{"chatId": "oc_1", "filePath": photo}), 200)
	if jsonx.MarshalString(o) != `{"ok":false,"messageId":null}` {
		t.Fatalf("photo fail %s", jsonx.MarshalString(o))
	}
	if routetest.Obj(t, f.reg, "POST", "/api/feishu/send-photo", `{"filePath":"/x"}`, 400).Val("error") != "chatId required" {
		t.Fatal("chatId")
	}
	if routetest.Obj(t, f.reg, "POST", "/api/feishu/send-file", `{"chatId":"c"}`, 400).Val("error") != "filePath required" {
		t.Fatal("filePath")
	}
	for _, b := range []string{`{"chatId":"c","filePath":"rel/x"}`, `{"chatId":"c","filePath":"/a/../b"}`, `{"chatId":1,"filePath":"/x"}`, `{"chatId":"c","filePath":"/x","caption":{}}`} {
		if _, err := routetest.Do(t, f.reg, "POST", "/api/feishu/send-file", b); err != httpx.ErrDefer {
			t.Fatalf("%s err %v", b, err)
		}
	}

	o = routetest.Obj(t, f.reg, "POST", "/api/feishu/messages/om_9/reaction", `{"emoji":"THUMBSUP"}`, 200)
	if jsonx.MarshalString(o) != `{"ok":true}` {
		t.Fatalf("reaction %s", jsonx.MarshalString(o))
	}
	calls = f.calls(t)
	if !strings.HasSuffix(calls[len(calls)-1], `|--profile alma-feishu api POST /open-apis/im/v1/messages/om_9/reactions --as bot --data {"reaction_type":{"emoji_type":"THUMBSUP"}}`) {
		t.Fatalf("reaction call %s", calls[len(calls)-1])
	}
	if routetest.Obj(t, f.reg, "POST", "/api/feishu/messages/om_9/reaction", `{}`, 400).Val("error") != "emoji required" {
		t.Fatal("emoji")
	}
	f.node.bridges = `{"feishu":null,"lark":{"bot":false}}`
	if o := routetest.Obj(t, f.reg, "POST", "/api/feishu/messages/om_9/reaction", `{"emoji":"OK"}`, 200); jsonx.MarshalString(o) != `{"ok":false}` {
		t.Fatalf("no bot %s", jsonx.MarshalString(o))
	}
	if o := routetest.Obj(t, f.reg, "POST", "/api/feishu/send-photo", `{"chatId":"c","filePath":"/x"}`, 200); jsonx.MarshalString(o) != `{"ok":false,"messageId":null}` {
		t.Fatalf("photo no bot %s", jsonx.MarshalString(o))
	}
}

func TestResult(t *testing.T) {
	for _, c := range []struct {
		res  Result
		want string
		err  bool
	}{
		{Result{0, `{"code":0,"data":{"a":1}}`, ""}, `{"a":1}`, false},
		{Result{0, `{"code":5,"msg":"no"}`, ""}, "", true},
		{Result{0, `{"ok":false,"error":{"m":1}}`, ""}, "", true},
		{Result{1, `plain`, ""}, "", true},
		{Result{0, ``, `{"x":2}`}, `{"x":2}`, false},
		{Result{0, `[1]`, ""}, `[1]`, false},
	} {
		v, err := result(c.res, "t")
		if (err != nil) != c.err || (err == nil && jsonx.MarshalString(v) != c.want) {
			t.Fatalf("%+v: %s %v", c.res, jsonx.MarshalString(v), err)
		}
	}
}

// refuseAll fails every request, so a test can never reach a real host.
type refuseAll struct{}

func (refuseAll) RoundTrip(r *http.Request) (*http.Response, error) {
	return nil, errors.New("test: network refused: " + r.URL.String())
}
