package simulators

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

const liveUDID = "0000AAAA-0000-0000-0000-000000000001"

// fakeProc is a SimTool that never runs: the test writes its stdout and
// reads its stdin lines.
type fakeProc struct {
	args     []string
	out      *io.PipeWriter
	lines    chan string
	exit     chan int
	killed   chan struct{}
	once     sync.Once
	killOnce sync.Once
}

func (f *fakeProc) record(kind byte, body []byte) {
	var head [5]byte
	binary.BigEndian.PutUint32(head[:4], uint32(len(body)+1))
	head[4] = kind
	_, _ = f.out.Write(append(head[:], body...))
}

func (f *fakeProc) event(js string) { f.record(2, []byte(js)) }

func (f *fakeProc) frame(w, h int, jpeg string) {
	b := make([]byte, 4, 4+len(jpeg))
	binary.BigEndian.PutUint16(b, uint16(w))
	binary.BigEndian.PutUint16(b[2:], uint16(h))
	f.record(1, append(b, jpeg...))
}

func (f *fakeProc) line(t *testing.T) string {
	t.Helper()
	select {
	case l := <-f.lines:
		return l
	case <-time.After(5 * time.Second):
		t.Fatal("no SimTool line")
		return ""
	}
}

func (f *fakeProc) quit(code int) {
	f.once.Do(func() {
		_ = f.out.Close()
		f.exit <- code
	})
}

type liveRig struct {
	t     *testing.T
	mu    sync.Mutex
	procs []*fakeProc
	calls []string
	list  string
	srv   *httptest.Server
	live  *Live
	rtc   *fakeRTC
	spawn chan *fakeProc
}

func newLiveRig(t *testing.T, state string) *liveRig {
	r := &liveRig{t: t, spawn: make(chan *fakeProc, 8), rtc: &fakeRTC{}}
	r.list = `{"devices":{"com.apple.CoreSimulator.SimRuntime.iOS-18-2":[{"udid":"` + liveUDID + `","name":"iPhone 16","state":"` + state + `","deviceTypeIdentifier":"com.apple.CoreSimulator.SimDeviceType.iPhone-16"}]}}`
	oldGOOS, oldRun, oldStart := goos, simctlRun, startProc
	goos = "darwin"
	simctlRun = func(_ context.Context, _ time.Duration, input *string, args ...string) (string, error) {
		r.mu.Lock()
		defer r.mu.Unlock()
		c := strings.Join(args, " ")
		if input != nil {
			c += " <" + *input
		}
		r.calls = append(r.calls, c)
		if args[0] == "list" {
			return r.list, nil
		}
		return "", nil
	}
	startProc = func(bin string, args, env []string) (*toolProc, error) {
		if bin != "/fake/SimTool" {
			t.Errorf("bin %q", bin)
		}
		inR, inW := io.Pipe()
		outR, outW := io.Pipe()
		f := &fakeProc{args: args, out: outW, lines: make(chan string, 64), exit: make(chan int, 1), killed: make(chan struct{})}
		go func() {
			sc := bufio.NewScanner(inR)
			for sc.Scan() {
				f.lines <- sc.Text()
			}
		}()
		r.mu.Lock()
		r.procs = append(r.procs, f)
		r.mu.Unlock()
		r.spawn <- f
		return &toolProc{
			stdin: inW, stdout: outR, stderr: strings.NewReader(""),
			kill: func() {
				f.killOnce.Do(func() { close(f.killed) })
				f.quit(-1)
			},
			wait: func() (int, bool) {
				code := <-f.exit
				return code, code == -1
			},
		}, nil
	}
	t.Cleanup(func() {
		r.srv.Close()
		goos, simctlRun, startProc = oldGOOS, oldRun, oldStart
	})
	r.live = &Live{RTC: r.rtc, SimTool: func() string { return "/fake/SimTool" }}
	r.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.live.ServeHTTP(w, req, liveUDID, req.Header.Get("X-Revoked") == "1", true)
	}))
	return r
}

func (r *liveRig) proc() *fakeProc {
	r.t.Helper()
	select {
	case f := <-r.spawn:
		return f
	case <-time.After(5 * time.Second):
		r.t.Fatal("no SimTool started")
		return nil
	}
}

func (r *liveRig) callList() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.calls...)
}

func (r *liveRig) dial(revoked bool) *websocket.Conn {
	r.t.Helper()
	h := http.Header{}
	if revoked {
		h.Set("X-Revoked", "1")
	}
	c, _, err := websocket.Dial(context.Background(), "ws"+strings.TrimPrefix(r.srv.URL, "http"), &websocket.DialOptions{HTTPHeader: h})
	if err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(func() { c.CloseNow() })
	return c
}

func wsNext(t *testing.T, c *websocket.Conn) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, d, err := c.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return string(d)
}

func wsSend(t *testing.T, c *websocket.Conn, s string) {
	t.Helper()
	if err := c.Write(context.Background(), websocket.MessageText, []byte(s)); err != nil {
		t.Fatal(err)
	}
}

func is(t *testing.T, got, want string) {
	t.Helper()
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

func eventuallyLive(t *testing.T, f func() bool) {
	t.Helper()
	for i := 0; i < 500; i++ {
		if f() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timed out")
}

// fakeRTC is the native app's bridge.
type fakeRTC struct {
	mu        sync.Mutex
	available bool
	ice       []any
	opts      []RTCOptions
	ev        RTCEvents
	sess      *fakeSession
}

type fakeSession struct {
	mu     sync.Mutex
	frames []string
	got    []string
	closed bool
}

func (f *fakeSession) note(s string) {
	f.mu.Lock()
	f.got = append(f.got, s)
	f.mu.Unlock()
}
func (f *fakeSession) SendFrame(data string, w, h int) {
	f.mu.Lock()
	f.frames = append(f.frames, data)
	f.mu.Unlock()
}
func (f *fakeSession) Answer(sdp string) { f.note("answer " + sdp) }
func (f *fakeSession) AddIce(c any)      { f.note("ice " + jsonx.MarshalString(c)) }
func (f *fakeSession) Close()            { f.note("close") }
func (f *fakeSession) log() string       { f.mu.Lock(); defer f.mu.Unlock(); return strings.Join(f.got, "|") }
func (f *fakeSession) frameList() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.frames...)
}
func (f *fakeRTC) Available() bool       { f.mu.Lock(); defer f.mu.Unlock(); return f.available }
func (f *fakeRTC) IceServers() []any     { f.mu.Lock(); defer f.mu.Unlock(); return f.ice }
func (f *fakeRTC) session() *fakeSession { f.mu.Lock(); defer f.mu.Unlock(); return f.sess }
func (f *fakeRTC) events() RTCEvents     { f.mu.Lock(); defer f.mu.Unlock(); return f.ev }
func (f *fakeRTC) lastOpts() []RTCOptions {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]RTCOptions(nil), f.opts...)
}
func (f *fakeRTC) Create(o RTCOptions, ev RTCEvents) (RTCSession, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.opts = append(f.opts, o)
	if o.RelayOnly {
		return nil, errors.New("bridge said no")
	}
	f.ev = ev
	f.sess = &fakeSession{}
	return f.sess, nil
}

func status(state, mode string) string {
	return `{"type":"status","state":"` + state + `","udid":"` + liveUDID + `","name":"iPhone 16","mode":"` + mode + `"}`
}

// G199: an iOS simulator's screen on Go (simulator-live.ts).
func TestG199SimulatorLive(t *testing.T) {
	r := newLiveRig(t, "Booted")
	c := r.dial(false)
	p := r.proc()
	is(t, strings.Join(p.args, " "), "serve "+liveUDID+" 1400 0.7 60")

	p.event(`{"type":"ready","name":"iPhone 16"}`)
	is(t, wsNext(t, c), status("live", "jpeg"))
	p.event(`{"type":"size","width":390,"height":844,"pixelWidth":1170,"pixelHeight":2532}`)
	is(t, wsNext(t, c), `{"type":"viewport","width":390,"height":844,"pixelWidth":1170,"pixelHeight":2532}`)
	p.event(`{"type":"size","width":"x"}`)
	is(t, wsNext(t, c), `{"type":"viewport","width":null,"height":null,"pixelWidth":null,"pixelHeight":null}`)
	p.frame(390, 844, "JPG")
	is(t, wsNext(t, c), `{"type":"frame","data":"SlBH","width":390,"height":844,"seq":1}`)
	wsSend(t, c, `{"type":"frame"}`)
	is(t, wsNext(t, c), `{"type":"frame","data":"SlBH","width":390,"height":844,"seq":2}`)
	p.event(`{"type":"error","message":"boom"}`)
	is(t, wsNext(t, c), `{"type":"error","message":"boom"}`)
	p.event(`{"type":"error","message":"boom"}`) // the same one once
	p.event(`{"type":"waiting"}`)
	is(t, wsNext(t, c), status("waiting", "jpeg"))

	// Input goes down SimTool's stdin.
	for _, in := range []string{
		`{"type":"touch","phase":"down","x":2,"y":0.25,"x2":0.5,"y2":-1}`,
		`{"type":"touch","phase":"weird","x":"a","y":0.5}`,
		`{"type":"button","name":"switcher"}`,
		`{"type":"button","name":"nope"}`,
		`{"type":"button","name":"lock","phase":"up"}`,
		`{"type":"button"}`,
		`{"type":"key","usage":0}`,
		`{"type":"key","usage":4,"phase":"down","mods":[225,"x",300,231]}`,
		`{"type":"rotate","dir":"left"}`,
		`{"type":"rotate","dir":"left"}`,
		`{"type":"rotate","dir":"up"}`,
	} {
		wsSend(t, c, in)
	}
	for _, want := range []string{
		`{"t":"touch","phase":"down","x":1,"y":0.25,"x2":0.5,"y2":0}`,
		`{"t":"touch","phase":"press","x":0,"y":0.5}`,
		`{"t":"button","name":"home","phase":"press"}`,
		`{"t":"button","name":"home","phase":"press"}`,
		`{"t":"button","name":"lock","phase":"up"}`,
		`{"t":"button","name":"home","phase":"press"}`,
		`{"t":"key","usage":4,"phase":"down","mods":[225,231]}`,
		`{"t":"orientation","value":3}`,
		// An iPhone never turns upside down.
		`{"t":"orientation","value":4}`,
	} {
		is(t, p.line(t), want)
	}
	wsSend(t, c, `{"type":"text","text":"hi"}`)
	is(t, p.line(t), `{"t":"key","usage":25,"phase":"press","mods":[227]}`)
	wsSend(t, c, `{"type":"appearance","value":"dark"}`)
	wsSend(t, c, `{"type":"appearance","value":"blue"}`)
	wsSend(t, c, `{"type":"shake"}`)
	eventuallyLive(t, func() bool { return len(r.callList()) == 4 })
	calls := r.callList()
	is(t, calls[0], "list -j devices available")
	is(t, calls[1], "pbcopy "+liveUDID+" <hi")
	async := calls[2:]
	sort.Strings(async)
	is(t, strings.Join(async, "|"), "notify_post "+liveUDID+" com.apple.UIKit.SimulatorShake|ui "+liveUDID+" appearance dark")

	// WebRTC: no bridge, then relay-only with no TURN server.
	wsSend(t, c, `{"type":"rtc_start"}`)
	is(t, wsNext(t, c), `{"type":"rtc","state":"unavailable"}`)
	r.rtc.mu.Lock()
	r.rtc.available = true
	r.rtc.mu.Unlock()
	wsSend(t, c, `{"type":"rtc_start","relayOnly":true}`)
	is(t, wsNext(t, c), `{"type":"rtc","state":"failed"}`)
	is(t, wsNext(t, c), `{"type":"error","message":"No TURN server available for a relay-only connection"}`)
	turn := jsonx.NewObject()
	turn.Set("urls", []any{"stun:example.invalid", "turns:example.invalid:443"})
	r.rtc.mu.Lock()
	r.rtc.ice = []any{turn}
	r.rtc.mu.Unlock()
	wsSend(t, c, `{"type":"rtc_start","relayOnly":true}`)
	is(t, wsNext(t, c), `{"type":"rtc","state":"failed"}`)
	is(t, wsNext(t, c), `{"type":"error","message":"bridge said no"}`)
	r.rtc.mu.Lock()
	r.rtc.ice = nil
	r.rtc.mu.Unlock()

	wsSend(t, c, `{"type":"rtc_start"}`)
	eventuallyLive(t, func() bool { return r.rtc.session() != nil })
	sess := r.rtc.session()
	o := r.rtc.lastOpts()[1]
	if o.Width != 390 || o.Height != 844 || o.MaxBitrate != 8_000_000 || o.StartBitrate != 3_000_000 || o.MinBitrate != 500_000 || o.RelayOnly {
		t.Fatalf("%+v", o)
	}
	eventuallyLive(t, func() bool { return len(sess.frameList()) == 1 })
	ev := r.rtc.events()
	ev.Offer("v=0")
	is(t, wsNext(t, c), `{"type":"rtc_offer","sdp":"v=0","iceServers":[{"urls":"stun:stun.cloudflare.com:3478"}]}`)
	ev.Ice(nil)
	is(t, wsNext(t, c), `{"type":"rtc_ice","candidate":null}`)
	wsSend(t, c, `{"type":"rtc_answer","sdp":"a"}`)
	wsSend(t, c, `{"type":"rtc_ice","candidate":{"c":1}}`)
	wsSend(t, c, `{"type":"rtc_ice","candidate":"no"}`)
	eventuallyLive(t, func() bool { return sess.log() == `answer a|ice {"c":1}` })
	live := jsonx.NewObject()
	live.Set("fps", 30)
	ev.Stats(live) // not connected yet: nothing

	ev.State("connected")
	is(t, wsNext(t, c), `{"type":"rtc","state":"connected"}`)
	is(t, wsNext(t, c), status("live", "video"))
	ev.Stats(live)
	is(t, wsNext(t, c), `{"type":"rtc_stats","fps":30}`)
	// Richer JPEGs for the video: a new SimTool.
	p2 := r.proc()
	<-p.killed
	is(t, strings.Join(p2.args, " "), "serve "+liveUDID+" 1400 0.85 60")
	// It starts portrait: told how the simulator is turned.
	is(t, p2.line(t), `{"t":"orientation","value":4}`)
	p.frame(1, 1, "OLD") // the old one's is not shown
	p2.frame(390, 844, "NEW")
	eventuallyLive(t, func() bool { return len(sess.frameList()) == 3 })
	is(t, sess.frameList()[2], "TkVX")
	ev.Input(`{"type":"rtc_stop"}`)
	ev.Input(`{"type":"touch","phase":"up","x":0.5,"y":0.5}`)
	is(t, p2.line(t), `{"t":"touch","phase":"up","x":0.5,"y":0.5}`)
	if sess.log() != `answer a|ice {"c":1}` {
		t.Fatal(sess.log())
	}

	ev.State("failed")
	is(t, wsNext(t, c), `{"type":"rtc","state":"failed"}`)
	is(t, wsNext(t, c), status("live", "jpeg"))
	is(t, wsNext(t, c), `{"type":"frame","data":"TkVX","width":390,"height":844,"seq":3}`)
	p3 := r.proc()
	<-p2.killed
	is(t, strings.Join(p3.args, " "), "serve "+liveUDID+" 1400 0.7 60")
	is(t, sess.log(), `answer a|ice {"c":1}|close`)
	ev.State("connected") // an old session's: nothing
	ev.Offer("late")

	// SimTool dies: the error it last told.
	p3.quit(3)
	is(t, wsNext(t, c), `{"type":"status","state":"error","udid":"`+liveUDID+`","name":"iPhone 16","mode":"jpeg","error":"boom"}`)

	_ = c.Close(websocket.StatusNormalClosure, "")
	eventuallyLive(t, func() bool {
		orientations.Lock()
		defer orientations.Unlock()
		return len(orientations.listeners[liveUDID]) == 0
	})
	forgetOrientation(liveUDID)
}

func TestG199SimulatorLiveBootAndErrors(t *testing.T) {
	r := newLiveRig(t, "Shutdown")
	setOrientation(liveUDID, 3)
	c := r.dial(false)
	is(t, wsNext(t, c), status("booting", "jpeg"))
	p := r.proc()
	if orientationOf(liveUDID) != 1 {
		t.Fatal("a booted simulator is upright")
	}
	is(t, strings.Join(r.callList(), "|"), "list -j devices available|boot "+liveUDID+"|bootstatus "+liveUDID+" -b")
	// A clean exit says nothing; gone does.
	p.event(`{"type":"gone"}`)
	is(t, wsNext(t, c), status("gone", "jpeg"))
	p.quit(0)
	wsSend(t, c, `{"type":"frame"}`) // no SimTool: dropped
	c.CloseNow()

	// Unknown udid, no helper, a revoked device, off macOS.
	r.mu.Lock()
	r.list = `{"devices":{}}`
	r.mu.Unlock()
	c = r.dial(false)
	is(t, wsNext(t, c), `{"type":"status","state":"error","udid":"`+liveUDID+`","name":"","mode":"jpeg","error":"No simulator with that UDID"}`)
	c.CloseNow()
	r.mu.Lock()
	r.list = strings.Replace(`{"devices":{"com.apple.CoreSimulator.SimRuntime.iOS-18-2":[{"udid":"U","name":"iPad Air","state":"Booted"}]}}`, `"U"`, `"`+liveUDID+`"`, 1)
	r.mu.Unlock()
	r.live.SimTool = func() string { return "" }
	c = r.dial(false)
	is(t, wsNext(t, c), `{"type":"status","state":"error","udid":"`+liveUDID+`","name":"iPad Air","mode":"jpeg","error":"The SimTool helper is not available"}`)
	c.CloseNow()

	c = r.dial(true)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _, err := c.Read(ctx)
	var ce websocket.CloseError
	if !errors.As(err, &ce) || ce.Code != 4403 || ce.Reason != "device_revoked" {
		t.Fatal(err)
	}

	goos = "linux"
	c = r.dial(false)
	is(t, wsNext(t, c), `{"type":"status","state":"error","udid":"`+liveUDID+`","name":"","mode":"jpeg","error":"iOS simulators run only on macOS"}`)
	c.CloseNow()

	// A paired phone removed: its socket closes.
	goos = "darwin"
	r.live.SimTool = func() string { return "/fake/SimTool" }
	c = r.dial(false)
	r.proc()
	eventuallyLive(t, func() bool {
		r.live.mu.Lock()
		defer r.live.mu.Unlock()
		return len(r.live.phones) == 1
	})
	r.live.ClosePhones(4403, "device_revoked")
	ctx2, cancel2 := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel2()
	for {
		if _, _, err = c.Read(ctx2); err != nil {
			break
		}
	}
	if !errors.As(err, &ce) || ce.Code != 4403 {
		t.Fatal(err)
	}
	forgetOrientation(liveUDID)
}

func TestG199Orientation(t *testing.T) {
	for _, c := range []struct {
		cur      int
		dir, fam string
		want     int
	}{
		{1, "left", "iPad", 3}, {3, "left", "iPad", 2}, {2, "left", "iPad", 4}, {4, "left", "iPad", 1},
		{1, "right", "iPad", 4}, {4, "right", "iPad", 2}, {2, "right", "iPad", 3}, {3, "right", "iPad", 1},
		{3, "left", "iPhone", 4}, {4, "right", "iPhone", 3}, {9, "left", "iPhone", 1},
	} {
		if got := nextOrientation(c.cur, c.dir, c.fam); got != c.want {
			t.Fatal(c, got)
		}
	}
	if !Owns(liveUDID) || !Owns("android:Pixel_8") || Owns("x") {
		t.Fatal("Owns")
	}
	if !hasTurn([]any{fallbackIce()[0], func() any { o := jsonx.NewObject(); o.Set("urls", "turn:x"); return o }()}) || hasTurn(fallbackIce()) {
		t.Fatal("hasTurn")
	}
}
