package computeruse

import (
	"bufio"
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// fakeDaemon answers {id, cmd, args} lines: by default {cmd, args} back,
// after an event line. args.fake picks another answer.
type fakeDaemon struct {
	path  string
	ln    net.Listener
	mu    sync.Mutex
	conns int
	// screenArgs is the last screen_windows call's args (G147).
	screenArgs string
}

func startFake(t *testing.T) *fakeDaemon {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "cu") // a socket path must stay short
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	f := &fakeDaemon{path: filepath.Join(dir, "d.sock")}
	if f.ln, err = net.Listen("unix", f.path); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.ln.Close() })
	go func() {
		for {
			c, err := f.ln.Accept()
			if err != nil {
				return
			}
			f.mu.Lock()
			f.conns++
			f.mu.Unlock()
			go f.serve(c)
		}
	}()
	return f
}

func (f *fakeDaemon) serve(c net.Conn) {
	defer c.Close()
	r := bufio.NewReader(c)
	for {
		line, err := r.ReadBytes('\n')
		if err != nil {
			return
		}
		v, _ := jsonx.Parse(line)
		req, _ := jsonx.AsObject(v)
		id := jsonx.MarshalString(req.Val("id"))
		args, _ := jsonx.AsObject(req.Val("args"))
		fake := ""
		if args != nil {
			fake, _ = args.Val("fake").(string)
		}
		out := ""
		switch {
		case fake == "sleep":
			time.Sleep(300 * time.Millisecond)
			out = `{"id":` + id + `,"ok":true,"data":"late"}`
		case fake == "nodata":
			out = `{"id":` + id + `,"ok":1}`
		case fake == "close":
			return
		case req.Val("cmd") == "screen_windows":
			f.mu.Lock()
			f.screenArgs = jsonx.MarshalString(req.Val("args"))
			f.mu.Unlock()
			out = `{"id":` + id + `,"ok":true,"data":{"windows":[{"id":7,"app":"Finder","title":"Downloads","focused":true}]}}`
		case strings.HasPrefix(fake, "error:"):
			out = `{"id":` + id + `,"ok":false` + strings.TrimPrefix(fake, "error:") + `}`
		default:
			d := jsonx.NewObject()
			d.Set("cmd", req.Val("cmd"))
			d.Set("args", req.Val("args"))
			o := jsonx.NewObject()
			o.Set("id", req.Val("id"))
			o.Set("ok", true)
			o.Set("data", d)
			out = `{"evt":true,"topic":"appshot.monitor","payload":{"id":` + id + `}}` + "\n\nnot json\n" + jsonx.MarshalString(o)
		}
		c.Write([]byte(out + "\n"))
	}
}

type harness struct {
	reg      *router.Registry
	d        *Driver
	info     nodebridge.CUDaemon
	infoErr  error
	ensures  int
	notes    []string
	shutdown int
}

func newHarness(t *testing.T, sock string) *harness {
	h := &harness{reg: router.New("")}
	helper := "/h/AlmaComputerUse"
	h.info = nodebridge.CUDaemon{HelperPath: &helper, SocketPath: sock}
	h.d = &Driver{
		GOOS: "darwin",
		Daemon: func(_ context.Context, ensure bool) (nodebridge.CUDaemon, error) {
			if ensure {
				h.ensures++
			}
			return h.info, h.infoErr
		},
		Shutdown: func(context.Context) error { h.shutdown++; return h.infoErr },
		Activity: func(_ context.Context, o *jsonx.Object) error {
			h.notes = append(h.notes, jsonx.MarshalString(o))
			return nil
		},
	}
	h.d.Register(h.reg)
	return h
}

func (h *harness) do(t *testing.T, method, path, body string) (int, string) {
	t.Helper()
	w, err := routetest.Do(t, h.reg, method, path, body)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	return w.Code, strings.TrimSpace(w.Body.String())
}

func TestB69Args(t *testing.T) {
	f := startFake(t)
	h := newHarness(t, f.path)
	for _, c := range []struct{ path, body, want string }{
		{"type", `{}`, `{"text":"","replace":true,"show_cursor":true}`},
		{"type", `{"ref":"e1","text":null,"replace":0,"show_cursor":false,"x":1}`, `{"ref":"e1","text":"","replace":true,"show_cursor":false}`},
		{"type_text", `{"show_cursor":null,"ref":null,"pid":4,"text":"hi"}`, `{"text":"hi","pid":4,"ref":null,"show_cursor":true}`},
		{"press", `{"key":"cmd+a","ref":"r"}`, `{"ref":"r","key":"cmd+a","show_cursor":true}`},
		{"press_key", `{"pid":2,"key":"esc","x":1}`, `{"key":"esc","pid":2}`},
		{"set_value", `{"value":false}`, `{"value":false}`},
		{"select_text", `{"suffix":"s","ref":"r"}`, `{"ref":"r","text":"","suffix":"s"}`},
		{"scroll", `{"pages":null,"direction":"up"}`, `{"direction":"up","pages":1,"show_cursor":true}`},
		{"scroll", `{"pages":0}`, `{"pages":0,"show_cursor":true}`},
		{"lens", `{}`, `{}`},
		{"lens", `{"enabled":null,"x":1}`, `{"enabled":null}`},
		{"launch_app", `{"bundle":"com.x","activates":"yes"}`, `{"bundle":"com.x","activates":false}`},
		{"click", `{"x":1.0,"y":2,"b":{"z":[1e2]}}`, `{"x":1,"y":2,"b":{"z":[100]}}`},
		{"shot", ``, `{}`},
	} {
		code, got := h.do(t, "POST", "/api/computer-use/"+c.path, c.body)
		if want := `{"cmd":"` + c.path + `","args":` + c.want + `}`; code != 200 || got != want {
			t.Errorf("%s %s: %d %s, want %s", c.path, c.body, code, got, want)
		}
	}
	for _, p := range []string{"ping", "permissions", "apps"} {
		if code, got := h.do(t, "GET", "/api/computer-use/"+p, ""); code != 200 || got != `{"cmd":"`+p+`","args":{}}` {
			t.Errorf("%s: %d %s", p, code, got)
		}
	}
	if code, got := h.do(t, "POST", "/api/computer-use/grant", `{"a":1}`); code != 200 || got != `{"cmd":"grant","args":{}}` {
		t.Errorf("grant: %d %s", code, got)
	}
	if h.ensures != 1 || f.conns != 1 {
		t.Fatalf("one connection is kept: ensures %d conns %d", h.ensures, f.conns)
	}
	for _, b := range []string{`[]`, `null`, `{bad`} {
		if _, err := routetest.Do(t, h.reg, "POST", "/api/computer-use/click", b); !errors.Is(err, httpx.ErrDefer) {
			t.Errorf("%s: %v", b, err)
		}
	}
}

func TestB69Activity(t *testing.T) {
	f := startFake(t)
	h := newHarness(t, f.path)
	h.do(t, "POST", "/api/computer-use/click", `{"threadId":"t1","bundle":"com.x","pid":3}`)
	h.do(t, "POST", "/api/computer-use/type", `{"threadId":"","bundle":1,"pid":"3"}`)
	h.do(t, "POST", "/api/computer-use/launch_app", `{"threadId":5}`)
	h.do(t, "POST", "/api/computer-use/snap", `{"threadId":"t1"}`)
	h.do(t, "POST", "/api/computer-use/select_text", `{"threadId":"t1"}`)
	if g := strings.Join(h.notes, " "); g != `{"threadId":"t1","bundle":"com.x","pid":3} {} {"threadId":5}` {
		t.Fatal(g)
	}
	// Unsupported platform: the middleware still runs.
	h.d.GOOS = "linux"
	if code, got := h.do(t, "POST", "/api/computer-use/raise", `{}`); code != 400 || !strings.HasPrefix(got, `{"error":"computer-use is macOS only (v1). For a web page`) {
		t.Fatal(code, got)
	}
	if len(h.notes) != 4 {
		t.Fatal(h.notes)
	}
}

func TestB69Errors(t *testing.T) {
	f := startFake(t)
	h := newHarness(t, f.path)
	for _, c := range []struct {
		fake string
		code int
		want string
	}{
		{`error:,"error":{"code":"invalid_arg","message":"bad ref","hint":"snap first"}`, 400, `{"error":"bad ref","code":"invalid_arg","hint":"snap first"}`},
		{`error:,"error":{"code":"ax_not_granted","message":"no","hint":null}`, 400, `{"error":"no","code":"ax_not_granted","hint":null}`},
		{`error:,"error":{"code":"weird","message":5}`, 500, `{"error":"5","code":"weird"}`},
		{`error:,"error":{"code":7}`, 500, `{"error":"","code":7}`},
		{`error:`, 500, `{"error":"unknown error","code":"internal"}`},
		{`error:,"error":null`, 500, `{"error":"unknown error","code":"internal"}`},
		{`error:,"error":false`, 500, `{"error":""}`},
	} {
		code, got := h.do(t, "POST", "/api/computer-use/windows", `{"fake":`+jsonx.MarshalString(c.fake)+`}`)
		if code != c.code || got != c.want {
			t.Errorf("%s: %d %s, want %d %s", c.fake, code, got, c.code, c.want)
		}
	}
	w, err := routetest.Do(t, h.reg, "POST", "/api/computer-use/windows", `{"fake":"nodata"}`)
	if err != nil || w.Code != 200 || w.Body.Len() != 0 || w.Header().Get("Content-Type") != "application/json; charset=utf-8" {
		t.Fatalf("no data: %v %d %q", err, w.Code, w.Body.String())
	}

	// The daemon goes away: in-flight requests hear helper_disconnected and
	// the next call connects again.
	if code, got := h.do(t, "POST", "/api/computer-use/windows", `{"fake":"close"}`); code != 500 || got != `{"error":"computer-use daemon disconnected.","code":"helper_disconnected"}` {
		t.Fatal(code, got)
	}
	if code, _ := h.do(t, "POST", "/api/computer-use/windows", `{}`); code != 200 || h.ensures != 2 {
		t.Fatal(code, h.ensures)
	}

	// Node's ensure fails.
	h.d.conn.close(newCUError("helper_stopped", "x"))
	h.info.Error = jsonx.NewObject()
	h.info.Error.Set("code", "helper_missing")
	h.info.Error.Set("message", "Alma Computer Use helper not found.")
	if code, got := h.do(t, "GET", "/api/computer-use/ping", ""); code != 500 || got != `{"error":"Alma Computer Use helper not found.","code":"helper_missing"}` {
		t.Fatal(code, got)
	}
	h.info.Error = nil
	h.info.Failure, h.info.HasFailure = "", true
	if code, got := h.do(t, "GET", "/api/computer-use/ping", ""); code != 500 || got != `{"error":"computer-use failed","code":"internal"}` {
		t.Fatal(code, got)
	}
	h.info.HasFailure = false
	h.info.SocketPath = filepath.Join(filepath.Dir(f.path), "gone.sock")
	// A missing unix socket is ENOENT on unix; Windows answers ECONNREFUSED.
	errno, sock := "ENOENT", h.info.SocketPath
	if runtime.GOOS == "windows" {
		errno, sock = "ECONNREFUSED", strings.ReplaceAll(sock, `\`, `\\`)
	}
	if code, got := h.do(t, "GET", "/api/computer-use/ping", ""); code != 500 || got != `{"error":"Failed to connect to computer-use daemon at `+sock+`: Error: connect `+errno+` `+sock+`","code":"helper_unreachable"}` {
		t.Fatal(code, got)
	}
	// The bridge itself fails: nothing was sent, so Node serves it.
	h.infoErr = errors.New("bridge down")
	if _, err := routetest.Do(t, h.reg, "GET", "/api/computer-use/ping", ""); !errors.Is(err, httpx.ErrDefer) {
		t.Fatal(err)
	}
}

func TestB69Timeouts(t *testing.T) {
	old := requestTimeout
	requestTimeout = 100 * time.Millisecond
	t.Cleanup(func() { requestTimeout = old })
	f := startFake(t)
	h := newHarness(t, f.path)
	type out struct {
		code int
		body string
	}
	res := make(chan out, 1)
	go func() {
		w, _ := routetest.Do(t, h.reg, "POST", "/api/computer-use/windows", `{"fake":"sleep"}`)
		res <- out{w.Code, strings.TrimSpace(w.Body.String())}
	}()
	time.Sleep(30 * time.Millisecond)
	code, got := h.do(t, "POST", "/api/computer-use/windows", `{}`)
	first := <-res
	if first.code != 500 || first.body != `{"error":"computer-use windows timed out after 100ms","code":"timeout"}` {
		t.Fatal(first)
	}
	if code != 500 || got != `{"error":"computer-use connection was reset: the helper did not finish windows within 100ms","code":"connection_reset"}` {
		t.Fatal(code, got)
	}
	if code, _ := h.do(t, "POST", "/api/computer-use/windows", `{}`); code != 200 || h.ensures != 2 {
		t.Fatal(code, h.ensures)
	}
}

func TestB69StatusShutdown(t *testing.T) {
	f := startFake(t)
	h := newHarness(t, f.path)
	if code, got := h.do(t, "GET", "/api/computer-use/status", ""); code != 200 || got != `{"available":true,"helper_path":"/h/AlmaComputerUse","platform":"darwin"}` {
		t.Fatal(code, got)
	}
	h.d.GOOS = "windows"
	h.info.HelperPath = nil
	if _, got := h.do(t, "GET", "/api/computer-use/status", ""); got != `{"available":false,"helper_path":null,"platform":"win32"}` {
		t.Fatal(got)
	}
	if h.ensures != 0 {
		t.Fatal("status must not start the daemon")
	}
	h.d.GOOS = "darwin"
	h.do(t, "GET", "/api/computer-use/ping", "")
	if code, got := h.do(t, "POST", "/api/computer-use/shutdown", ""); code != 200 || got != `{"shut_down":true}` || h.shutdown != 1 || h.d.conn != nil {
		t.Fatal(code, got)
	}
	h.do(t, "GET", "/api/computer-use/ping", "")
	if f.conns != 2 {
		t.Fatal(f.conns)
	}
	h.infoErr = errors.New("bridge down")
	for _, p := range []string{"status", "shutdown"} {
		m := "GET"
		if p == "shutdown" {
			m = "POST"
		}
		if _, err := routetest.Do(t, h.reg, m, "/api/computer-use/"+p, ""); !errors.Is(err, httpx.ErrDefer) {
			t.Fatal(p, err)
		}
	}
}
