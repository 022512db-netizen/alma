package pip

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
)

type fakeTimer struct {
	d       time.Duration
	f       func()
	stopped bool
}

type fakeDaemon struct {
	mu    sync.Mutex
	calls []string
	reply func(cmd string, args map[string]any) (json.RawMessage, error)
}

func (d *fakeDaemon) Call(cmd string, args any, _ time.Duration) (json.RawMessage, error) {
	m := args.(map[string]any)
	d.mu.Lock()
	d.calls = append(d.calls, cmd+" "+fmt.Sprint(m))
	reply := d.reply
	d.mu.Unlock()
	return reply(cmd, m)
}

func (d *fakeDaemon) log() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.calls...)
}

type rig struct {
	t       *testing.T
	svc     *Service
	reg     *router.Registry
	mu      sync.Mutex
	now     time.Time
	timers  []*fakeTimer
	tickers []*fakeTimer
	enabled bool
	logs    []string
	daemon  *fakeDaemon
	tmp     string
}

func newRig(t *testing.T) *rig {
	t.Setenv("ALMA_USER_DATA_DIR", t.TempDir())
	r := &rig{t: t, now: time.UnixMilli(1000), enabled: true, tmp: t.TempDir()}
	r.daemon = &fakeDaemon{reply: func(string, map[string]any) (json.RawMessage, error) {
		return nil, errors.New("no daemon")
	}}
	r.svc = New(Options{
		Now: func() time.Time { r.mu.Lock(); defer r.mu.Unlock(); return r.now },
		AfterFunc: func(d time.Duration, f func()) func() {
			r.mu.Lock()
			defer r.mu.Unlock()
			ft := &fakeTimer{d: d, f: f}
			r.timers = append(r.timers, ft)
			return func() { r.mu.Lock(); ft.stopped = true; r.mu.Unlock() }
		},
		Every: func(d time.Duration, f func()) func() {
			r.mu.Lock()
			defer r.mu.Unlock()
			ft := &fakeTimer{d: d, f: f}
			r.tickers = append(r.tickers, ft)
			return func() { r.mu.Lock(); ft.stopped = true; r.mu.Unlock() }
		},
		Enabled:   func(context.Context) bool { r.mu.Lock(); defer r.mu.Unlock(); return r.enabled },
		Daemon:    r.daemon,
		TempDir:   r.tmp,
		NoBrowser: func(ws any) string { return fmt.Sprintf("no browser for %v", ws) },
		Logf: func(format string, args ...any) {
			r.mu.Lock()
			r.logs = append(r.logs, fmt.Sprintf(format, args...))
			r.mu.Unlock()
		},
	})
	t.Cleanup(r.svc.Close)
	r.reg = router.New("")
	r.svc.Register(r.reg, Group)
	return r
}

func (r *rig) advance(d time.Duration) {
	r.mu.Lock()
	r.now = r.now.Add(d)
	r.mu.Unlock()
}

// fire runs the pending timers of duration d (each once).
func (r *rig) fire(d time.Duration) int {
	r.mu.Lock()
	var run []*fakeTimer
	for _, ft := range r.timers {
		if ft.d == d && !ft.stopped {
			ft.stopped = true
			run = append(run, ft)
		}
	}
	r.mu.Unlock()
	for _, ft := range run {
		ft.f()
	}
	return len(run)
}

func (r *rig) do(method, target, ct, body string) (int, string) {
	r.t.Helper()
	code, out, err := r.try(method, target, ct, body, nil)
	if err != nil {
		r.t.Fatalf("%s %s: %v", method, target, err)
	}
	return code, out
}

func (r *rig) try(method, target, ct, body string, hdr map[string]string) (int, string, error) {
	r.t.Helper()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if ct != "" {
		req.Header.Set("Content-Type", ct)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rt := r.reg.Lookup(req)
	if rt == nil {
		r.t.Fatalf("no route %s %s", method, target)
	}
	rec := httptest.NewRecorder()
	var b []byte
	if rt.WantBody {
		b = []byte(body)
	}
	if err := rt.Handler(rec, req, b, false); err != nil {
		return 0, "", err
	}
	return rec.Code, strings.TrimSpace(rec.Body.String()), nil
}

const js = "application/json"

func (r *rig) state() string {
	_, out := r.do("GET", "/api/pip/state", "", "")
	return out
}

func TestPresentStateInvalidateHide(t *testing.T) {
	r := newRig(t)
	if got := r.state(); got != `{"open":false,"activeItemId":null,"items":[],"bounds":null}` {
		t.Fatal(got)
	}
	for _, body := range []string{`{}`, `{"id":"x"}`, `{"id":"x","kind":"tab"}`, `{"kind":"browser"}`, `{"id":0,"kind":"browser"}`} {
		if code, out := r.do("POST", "/api/pip/present", js, body); code != 400 || out != `{"error":"id and kind (\"browser\" | \"computer\") are required"}` {
			t.Fatal(body, code, out)
		}
	}
	code, out := r.do("POST", "/api/pip/present", js, `{"workspace":"ws","threadId":"t1","kind":"browser","id":"b1"}`)
	item := `{"id":"b1","kind":"browser","label":"Browser","threadId":"t1","workspace":"ws","createdAt":1000,"updatedAt":1000}`
	if code != 200 || out != `{"ok":true,"activeItemId":"b1","items":[`+item+`]}` {
		t.Fatal(code, out)
	}
	r.advance(time.Second)
	r.do("POST", "/api/pip/present", js, `{"id":"b1","kind":"browser","label":"Docs"}`)
	item = `{"id":"b1","kind":"browser","label":"Docs","threadId":"t1","workspace":"ws","createdAt":1000,"updatedAt":2000}`
	r.advance(time.Second)
	r.do("POST", "/api/pip/present", js, `{"id":"c1","kind":"computer","displayId":2}`)
	citem := `{"id":"c1","kind":"computer","label":"Screen","displayId":2,"createdAt":3000,"updatedAt":3000}`
	if got := r.state(); got != `{"open":false,"activeItemId":"c1","items":[`+item+`,`+citem+`],"bounds":null}` {
		t.Fatal(got)
	}

	if code, out := r.do("POST", "/api/pip/invalidate", js, `{}`); code != 400 || out != `{"error":"id or threadId is required"}` {
		t.Fatal(code, out)
	}
	// The thread's item plays its exit, then goes; the other thread's stays.
	if _, out := r.do("POST", "/api/pip/invalidate", js, `{"threadId":"t1"}`); out != `{"ok":true,"items":[`+item+`,`+citem+`]}` {
		t.Fatal(out)
	}
	if n := r.fire(invalidateDelay); n != 1 {
		t.Fatal("timers", n)
	}
	if got := r.state(); got != `{"open":false,"activeItemId":"c1","items":[`+citem+`],"bounds":null}` {
		t.Fatal(got)
	}
	r.do("POST", "/api/pip/invalidate", js, `{"id":"nope"}`)
	if n := r.fire(invalidateDelay); n != 0 {
		t.Fatal("unknown id scheduled", n)
	}
	r.do("POST", "/api/pip/invalidate", js, `{"id":"c1"}`)
	r.fire(invalidateDelay)
	if got := r.state(); got != `{"open":false,"activeItemId":null,"items":[],"bounds":null}` {
		t.Fatal(got)
	}

	r.do("POST", "/api/pip/present", js, `{"id":"b2","kind":"browser"}`)
	if code, out := r.do("POST", "/api/pip/hide", "", ""); code != 200 || out != `{"ok":true,"open":false}` {
		t.Fatal(code, out)
	}
	if got := r.state(); got != `{"open":false,"activeItemId":null,"items":[],"bounds":null}` {
		t.Fatal(got)
	}
}

// A timer deletes the id even when it was presented again meanwhile, and
// an active item that goes leaves no active one.
func TestInvalidateRacesAndActive(t *testing.T) {
	r := newRig(t)
	r.do("POST", "/api/pip/present", js, `{"id":"a","kind":"browser"}`)
	r.advance(time.Millisecond)
	r.do("POST", "/api/pip/present", js, `{"id":"b","kind":"browser"}`)
	r.do("POST", "/api/pip/invalidate", js, `{"id":"b"}`)
	r.do("POST", "/api/pip/present", js, `{"id":"b","kind":"browser"}`)
	r.fire(invalidateDelay)
	if got := r.state(); !strings.HasPrefix(got, `{"open":false,"activeItemId":null,"items":[{"id":"a"`) || strings.Contains(got, `"id":"b"`) {
		t.Fatal(got)
	}
	// String(id): a number id is not the string one.
	r.do("POST", "/api/pip/present", js, `{"id":5,"kind":"computer"}`)
	r.do("POST", "/api/pip/invalidate", js, `{"id":5}`)
	if n := r.fire(invalidateDelay); n != 0 || !strings.Contains(r.state(), `"activeItemId":5`) {
		t.Fatal(n, r.state())
	}
	// A timer outliving a hide still closes an empty stack harmlessly.
	r.do("POST", "/api/pip/invalidate", js, `{"id":"a"}`)
	r.do("POST", "/api/pip/hide", js, `{}`)
	r.fire(invalidateDelay)
	if got := r.state(); got != `{"open":false,"activeItemId":null,"items":[],"bounds":null}` {
		t.Fatal(got)
	}
}

func TestMoveAndBodies(t *testing.T) {
	r := newRig(t)
	for _, body := range []string{``, `{"x":1}`, `{"x":"1","y":2}`, `{"x":1,"y":null}`} {
		if code, out := r.do("POST", "/api/pip/move", js, body); code != 400 || out != `{"error":"x and y (numbers) are required"}` {
			t.Fatal(body, code, out)
		}
	}
	if code, out := r.do("POST", "/api/pip/move", js, `{"x":40,"y":60.5}`); code != 200 || out != `{"moved":false,"bounds":null}` {
		t.Fatal(code, out)
	}
	// Not express.json's to read: an empty body.
	if code, _ := r.do("POST", "/api/pip/present", "text/plain", `{"id":"x","kind":"browser"}`); code != 400 {
		t.Fatal(code)
	}
	for _, c := range []struct {
		method, target, ct, body string
		hdr                      map[string]string
	}{
		{"POST", "/api/pip/present", js, `{"id":`, nil},
		{"POST", "/api/pip/present", js, `["x"]`, nil},
		{"POST", "/api/pip/hide", js, `{}`, map[string]string{"Content-Encoding": "gzip"}},
		{"GET", "/api/pip/state", "", `{}`, nil},
		{"GET", "/api/pip/frame?item=%zz", "", ``, nil},
	} {
		if _, _, err := r.try(c.method, c.target, c.ct, c.body, c.hdr); !errors.Is(err, httpx.ErrDefer) {
			t.Fatal(c, err)
		}
	}
}

func TestComputerUseActivity(t *testing.T) {
	r := newRig(t)
	r.do("POST", "/api/pip/computer-use-activity", js, `{"bundle":"com.apple.finder","pid":42}`)
	item := `{"id":"computer:desktop","kind":"computer","label":"Finder","targetBundle":"com.apple.finder","targetPid":42,"createdAt":1000,"updatedAt":1000}`
	if got := r.state(); got != `{"open":false,"activeItemId":"computer:desktop","items":[`+item+`],"bounds":null}` {
		t.Fatal(got)
	}
	// A later action naming no app keeps the remembered one.
	r.svc.Hide()
	r.advance(time.Second)
	r.svc.NoteActivity(context.Background(), Activity{ThreadID: "t9", Pid: "7"})
	item = `{"id":"computer:desktop","kind":"computer","label":"Finder","threadId":"t9","targetBundle":"com.apple.finder","targetPid":42,"createdAt":2000,"updatedAt":2000}`
	if got := r.state(); got != `{"open":false,"activeItemId":"computer:desktop","items":[`+item+`],"bounds":null}` {
		t.Fatal(got)
	}
	// The idle timer: only the latest one ends the session.
	r.svc.NoteActivity(context.Background(), Activity{})
	r.mu.Lock()
	var idle []*fakeTimer
	for _, ft := range r.timers {
		if ft.d == idleClose {
			idle = append(idle, ft)
		}
	}
	r.mu.Unlock()
	if len(idle) != 3 || !idle[0].stopped || !idle[1].stopped || idle[2].stopped {
		t.Fatal("idle timers", len(idle))
	}
	idle[1].f() // a stale timer that fired anyway
	if r.fire(invalidateDelay) != 0 {
		t.Fatal("stale idle timer ended the session")
	}
	r.fire(idleClose)
	r.fire(invalidateDelay)
	if got := r.state(); got != `{"open":false,"activeItemId":null,"items":[],"bounds":null}` {
		t.Fatal(got)
	}
	// The next session starts unscoped.
	r.svc.NoteActivity(context.Background(), Activity{})
	if got := r.state(); !strings.Contains(got, `"label":"Screen","createdAt"`) {
		t.Fatal(got)
	}
	// Switched off: nothing raised, the action still clocked.
	r.svc.Hide()
	r.mu.Lock()
	r.enabled = false
	r.mu.Unlock()
	r.advance(time.Second)
	r.do("POST", "/api/pip/computer-use-activity", js, `{"bundle":"com.x.Other"}`)
	if got := r.state(); !strings.Contains(got, `"items":[]`) {
		t.Fatal(got)
	}
	if !r.svc.lastAction.Equal(r.now) {
		t.Fatal("action not clocked")
	}
}

func TestAppLabel(t *testing.T) {
	for in, want := range map[string]string{
		"com.apple.finder": "Finder", "com.foo.my-app": "My app", "com.x.SomeApp": "Some App",
		"com.x.": "", "x__y--z": "X y z", "Safari": "Safari", "com.x.élan": "Élan",
	} {
		if got := AppLabel(in); got != want {
			t.Errorf("AppLabel(%q) = %q, want %q", in, got, want)
		}
	}
}

func (r *rig) tick() {
	r.mu.Lock()
	var run []*fakeTimer
	for _, ft := range r.tickers {
		if !ft.stopped {
			run = append(run, ft)
		}
	}
	r.mu.Unlock()
	for _, ft := range run {
		ft.f()
	}
}

func (r *rig) waitIdle(k string) {
	r.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		r.svc.mu.Lock()
		p := r.svc.pumps[k]
		busy := p != nil && p.inFlight
		r.svc.mu.Unlock()
		if !busy {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	r.t.Fatal("capture never finished")
}

func TestFramePump(t *testing.T) {
	r := newRig(t)
	jpeg := []byte{0xff, 0xd8, 1, 2, 3}
	r.daemon.reply = func(cmd string, args map[string]any) (json.RawMessage, error) {
		if cmd == "shot" {
			if err := os.WriteFile(args["out"].(string), jpeg, 0o600); err != nil {
				return nil, err
			}
			return json.RawMessage(`{"path":"x","width":10,"height":5,"cursor":{"x":0.5,"y":0.25}}`), nil
		}
		return nil, errors.New("display refused")
	}
	if _, out := r.do("GET", "/api/pip/frame?item=nope", "", ""); out != `{"success":false,"error":"No such PIP item"}` {
		t.Fatal(out)
	}
	r.svc.NoteActivity(context.Background(), Activity{Bundle: "com.apple.finder"})
	k := mapKey(ComputerItemID)
	wait := `{"success":false,"error":"Waiting for the first desktop frame"}`
	if _, out := r.do("GET", "/api/pip/frame?item=computer:desktop", "", ""); out != wait {
		t.Fatal(out)
	}
	r.mu.Lock()
	if len(r.tickers) != 1 || r.tickers[0].d != pumpInterval {
		t.Fatal("pump", len(r.tickers))
	}
	r.mu.Unlock()
	// An action just now: the pump stands aside.
	r.tick()
	if len(r.daemon.log()) != 0 {
		t.Fatal("captured during an action", r.daemon.log())
	}
	r.advance(yieldToAction)
	r.tick()
	r.waitIdle(k)
	out := filepath.Join(r.tmp, "alma-pip-computer_desktop.jpg")
	if got := r.daemon.log(); len(got) != 1 || got[0] != "shot map[bundle:com.apple.finder max_width:1024 out:"+out+"]" {
		t.Fatal(got)
	}
	want := `{"success":true,"image_base64":"` + base64.StdEncoding.EncodeToString(jpeg) + `","title":"Finder","cursor":{"x":0.5,"y":0.25}}`
	if _, got := r.do("GET", "/api/pip/frame?item=computer:desktop", "", ""); got != want {
		t.Fatal(got)
	}

	// The app's window refused: the display, inline.
	r.daemon.reply = func(cmd string, args map[string]any) (json.RawMessage, error) {
		if cmd == "shot" {
			return nil, errors.New("no window")
		}
		return json.RawMessage(`{"path":"x","width":1,"height":1,"data":"QUJD"}`), nil
	}
	r.tick()
	r.waitIdle(k)
	if got := r.daemon.log(); len(got) != 3 || got[2] != "shot_display map[inline:true max_width:1024 out:"+out+" quality:0.5]" {
		t.Fatal(got)
	}
	if _, got := r.do("GET", "/api/pip/frame?item=computer:desktop", "", ""); got != `{"success":true,"image_base64":"QUJD","title":"Finder"}` {
		t.Fatal(got)
	}

	// Failures keep the last picture and are logged on the first.
	r.daemon.reply = func(string, map[string]any) (json.RawMessage, error) { return nil, errors.New("boom") }
	r.tick()
	r.waitIdle(k)
	r.tick()
	r.waitIdle(k)
	r.mu.Lock()
	logs := append([]string(nil), r.logs...)
	r.mu.Unlock()
	if len(logs) != 1 || logs[0] != "[PIP] desktop capture failed (1x): boom" {
		t.Fatal(logs)
	}
	if _, got := r.do("GET", "/api/pip/frame?item=computer:desktop", "", ""); !strings.Contains(got, `"QUJD"`) {
		t.Fatal(got)
	}

	// A wedged capture is dropped after the watchdog.
	block := make(chan struct{})
	r.daemon.reply = func(string, map[string]any) (json.RawMessage, error) { <-block; return nil, errors.New("late") }
	r.tick()
	time.Sleep(20 * time.Millisecond)
	n := len(r.daemon.log())
	r.tick()
	r.advance(captureWatchdog + time.Millisecond)
	r.tick()
	r.mu.Lock()
	wedged := r.logs[len(r.logs)-1]
	r.mu.Unlock()
	if len(r.daemon.log()) != n || !strings.HasPrefix(wedged, "[PIP] desktop capture wedged") {
		t.Fatal(wedged, r.daemon.log())
	}
	close(block)
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		r.svc.mu.Lock()
		f := r.svc.pumps[k].failures
		r.svc.mu.Unlock()
		if f == 3 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the wedged capture never came back", f)
		}
	}

	// The item gone, its pump stops and its picture file goes.
	if err := os.WriteFile(out, jpeg, 0o600); err != nil {
		t.Fatal(err)
	}
	r.svc.Hide()
	r.mu.Lock()
	stopped := r.tickers[0].stopped
	r.mu.Unlock()
	if _, err := os.Stat(out); !stopped || !os.IsNotExist(err) {
		t.Fatal("pump left running", stopped, err)
	}
}

func TestFrameDisplayAndBrowser(t *testing.T) {
	r := newRig(t)
	var args map[string]any
	r.daemon.reply = func(cmd string, a map[string]any) (json.RawMessage, error) {
		args = a
		return json.RawMessage(`{"data":"Wg=="}`), nil
	}
	r.do("POST", "/api/pip/present", js, `{"id":"c,d","kind":"computer","displayId":3}`)
	r.do("GET", "/api/pip/frame?item=c&item=d", "", "")
	r.tick()
	r.waitIdle(mapKey("c,d"))
	if args["display_id"] != 3.0 || !strings.HasSuffix(args["out"].(string), "alma-pip-c_d.jpg") {
		t.Fatal(args)
	}
	if _, got := r.do("GET", "/api/pip/frame?item=c,d", "", ""); got != `{"success":true,"image_base64":"Wg==","title":"Screen"}` {
		t.Fatal(got)
	}
	// Invalidated: the pump stops with the item.
	r.do("POST", "/api/pip/invalidate", js, `{"id":"c,d"}`)
	r.fire(invalidateDelay)
	r.mu.Lock()
	stopped := r.tickers[0].stopped
	r.mu.Unlock()
	if !stopped {
		t.Fatal("pump outlived its item")
	}

	r.do("POST", "/api/pip/present", js, `{"id":"b","kind":"browser","workspace":"w1"}`)
	r.do("POST", "/api/pip/present", js, `{"id":"b0","kind":"browser"}`)
	if _, got := r.do("GET", "/api/pip/frame?item=b", "", ""); got != `{"success":false,"error":"no browser for w1"}` {
		t.Fatal(got)
	}
	if _, got := r.do("GET", "/api/pip/frame?item=b0", "", ""); got != `{"success":false,"error":"no browser for <nil>"}` {
		t.Fatal(got)
	}
}

func TestIabPipAction(t *testing.T) {
	r := newRig(t)
	// Nothing to hide: the stack closes.
	r.svc.NoteActivity(context.Background(), Activity{})
	if code, out := r.do("POST", "/api/iab/pip/hide", js, `{}`); code != 200 || out != `{"open":false}` {
		t.Fatal(code, out)
	}
	if got := r.state(); !strings.Contains(got, `"items":[]`) {
		t.Fatal(got)
	}
	if _, out := r.do("POST", "/api/iab/pip/show", "", ""); out != `{"open":false}` {
		t.Fatal(out)
	}
	r.advance(time.Millisecond)
	if _, out := r.do("POST", "/api/iab/pip/toggle", js, `{"workspace":"w1"}`); out != `{"open":false}` {
		t.Fatal(out) // the first browser item (sole) has no workspace
	}
	want := `{"open":false,"activeItemId":"browser:w1","items":[` +
		`{"id":"browser:sole","kind":"browser","label":"Browser","createdAt":1000,"updatedAt":1000},` +
		`{"id":"browser:w1","kind":"browser","label":"Browser","workspace":"w1","createdAt":1001,"updatedAt":1001}],"bounds":null}`
	if got := r.state(); got != want {
		t.Fatal(got)
	}
	r.do("POST", "/api/iab/pip/frame", js, `{"workspace":"w1"}`) // no such action: answered, nothing done
	r.svc.NoteActivity(context.Background(), Activity{})
	r.do("POST", "/api/iab/pip/hide", js, `{}`)
	if n := r.fire(invalidateDelay); n != 2 {
		t.Fatal("browser items retired", n)
	}
	if got := r.state(); !strings.Contains(got, `"items":[{"id":"computer:desktop"`) {
		t.Fatal(got)
	}
}

func TestIabPipActionHostForward(t *testing.T) {
	var gotAction string
	var gotWS any
	connected := true
	r := newRig(t)
	r.svc.opts.IabPipHost = func(_ context.Context, action string, req *jsonx.Object) (int, any, bool) {
		if !connected {
			return 0, nil, false
		}
		gotAction = action
		gotWS = req.Val("workspace")
		return 200, map[string]any{"open": action != "hide", "workspace": "w1"}, true
	}
	for _, action := range []string{"show", "status", "toggle", "hide"} {
		code, out := r.do("POST", "/api/iab/pip/"+action, js, `{"workspace":"w1"}`)
		if code != 200 || gotAction != action || gotWS != "w1" {
			t.Fatalf("%s: code=%d out=%s gotAction=%q gotWS=%v", action, code, out, gotAction, gotWS)
		}
		wantOpen := action != "hide"
		if wantOpen && !strings.Contains(out, `"open":true`) {
			t.Fatalf("%s: want open=true, got %s", action, out)
		}
		if !wantOpen && !strings.Contains(out, `"open":false`) {
			t.Fatalf("%s: want open=false, got %s", action, out)
		}
	}
	// Unknown actions and disconnected host fall back to headless behavior.
	gotAction = ""
	if code, out := r.do("POST", "/api/iab/pip/frame", js, `{"workspace":"w1"}`); code != 200 || gotAction != "" {
		t.Fatalf("unknown action should not forward: code=%d out=%s gotAction=%q", code, out, gotAction)
	}
	connected = false
	if code, out := r.do("POST", "/api/iab/pip/show", js, `{"workspace":"w1"}`); code != 200 || out != `{"open":false,"workspace":"w1"}` {
		t.Fatalf("disconnected fallback failed: code=%d out=%s", code, out)
	}
}

func TestEnabledSetting(t *testing.T) {
	for _, c := range []struct {
		raw  string
		err  error
		want bool
	}{{`{}`, nil, true}, {`{"computerUsePipEnabled":false}`, nil, false}, {`{"computerUsePipEnabled":0}`, nil, true}, {``, errors.New("x"), true}} {
		f := Enabled(func(context.Context) (*jsonxObject, error) {
			if c.raw == "" {
				return nil, c.err
			}
			return parseObj(t, c.raw), c.err
		})
		if got := f(context.Background()); got != c.want {
			t.Errorf("%s: %v", c.raw, got)
		}
	}
}

type jsonxObject = jsonx.Object

func parseObj(t *testing.T, raw string) *jsonx.Object {
	t.Helper()
	v, err := jsonx.Parse([]byte(raw))
	o, ok := jsonx.AsObject(v)
	if err != nil || !ok {
		t.Fatal(raw, err)
	}
	return o
}
