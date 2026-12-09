package simulators

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"image/jpeg"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

const androidID = "android:Pixel_9"

// fakeEmu is the emulator's EmulatorController as an http.RoundTripper:
// no socket is ever opened.
type fakeEmu struct {
	t       *testing.T
	mu      sync.Mutex
	calls   []string
	status  []byte
	streams chan *fakeStream
	shots   chan []byte
	// trailersOnly answers streamScreenshot with this grpc-status at once.
	trailersOnly string
}

type fakeStream struct {
	w       *io.PipeWriter
	trailer http.Header
}

func (s *fakeStream) send(msg []byte) {
	var head [5]byte
	binary.BigEndian.PutUint32(head[1:], uint32(len(msg)))
	_, _ = s.w.Write(append(head[:], msg...))
}

func (s *fakeStream) end(status string) {
	s.trailer.Set("Grpc-Status", status)
	_ = s.w.Close()
}

func (e *fakeEmu) RoundTrip(req *http.Request) (*http.Response, error) {
	body, _ := io.ReadAll(req.Body)
	method := strings.TrimPrefix(req.URL.Path, grpcService)
	if req.Header.Get("Authorization") != "Bearer tok" || req.Header.Get("Content-Type") != "application/grpc" || req.URL.Host != "emulator.invalid" {
		e.t.Errorf("request %s %v", req.URL, req.Header)
	}
	if len(body) < 5 || int(binary.BigEndian.Uint32(body[1:5])) != len(body)-5 {
		e.t.Errorf("%s: bad frame %x", method, body)
	}
	e.mu.Lock()
	e.calls = append(e.calls, method+" "+hex.EncodeToString(body[5:]))
	e.mu.Unlock()
	h := http.Header{"Content-Type": {"application/grpc"}}
	if method == "streamScreenshot" {
		if e.trailersOnly != "" {
			h.Set("Grpc-Status", e.trailersOnly)
			h.Set("Grpc-Message", "no")
			return &http.Response{StatusCode: 200, Header: h, Body: io.NopCloser(strings.NewReader(""))}, nil
		}
		pr, pw := io.Pipe()
		s := &fakeStream{w: pw, trailer: http.Header{}}
		go func() {
			<-req.Context().Done()
			_ = pw.CloseWithError(req.Context().Err())
		}()
		e.streams <- s
		return &http.Response{StatusCode: 200, Header: h, Body: pr, Trailer: s.trailer}, nil
	}
	var msg []byte
	switch method {
	case "getStatus":
		msg = e.status
	case "getScreenshot":
		select {
		case msg = <-e.shots:
		case <-time.After(5 * time.Second):
			return nil, errors.New("no shot")
		}
	}
	frame := make([]byte, 5, 5+len(msg))
	binary.BigEndian.PutUint32(frame[1:], uint32(len(msg)))
	return &http.Response{StatusCode: 200, Header: h, Body: io.NopCloser(bytes.NewReader(append(frame, msg...))), Trailer: http.Header{"Grpc-Status": {"0"}}}, nil
}

func (e *fakeEmu) count() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.calls)
}

func (e *fakeEmu) take() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := e.calls
	e.calls = nil
	return out
}

func (e *fakeEmu) stream(t *testing.T) *fakeStream {
	t.Helper()
	select {
	case s := <-e.streams:
		return s
	case <-time.After(5 * time.Second):
		t.Fatal("no streamScreenshot")
		return nil
	}
}

func shotMsg(rot int64, w, h int) []byte {
	format := pb{}.bytes(2, pb{}.varint(1, rot)).varint(3, int64(w)).varint(4, int64(h))
	rgba := bytes.Repeat([]byte{200, 100, 50, 255}, w*h)
	return pb{}.bytes(1, format).bytes(4, rgba)
}

type androidRig struct {
	emu     *fakeEmu
	srv     *httptest.Server
	alive   atomic.Bool
	mu      sync.Mutex
	boots   []string
	shell   []string
	adb     []string
	bootErr error
}

func (r *androidRig) note(list *[]string, s string) {
	r.mu.Lock()
	*list = append(*list, s)
	r.mu.Unlock()
}

func (r *androidRig) got(list *[]string) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), *list...)
}

func newAndroidRig(t *testing.T, keyboard bool) *androidRig {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	for _, k := range []string{"ANDROID_SDK_ROOT", "ANDROID_USER_HOME", "ANDROID_EMULATOR_HOME", "XDG_RUNTIME_DIR"} {
		t.Setenv(k, "")
	}
	sdk := filepath.Join(dir, "sdk")
	t.Setenv("ANDROID_HOME", sdk)
	avds := filepath.Join(dir, "avd")
	t.Setenv("ANDROID_AVD_HOME", avds)
	write(t, filepath.Join(sdk, "emulator", "emulator"), "")
	kb := "no"
	if keyboard {
		kb = "yes"
	}
	write(t, filepath.Join(avds, "Pixel_9.ini"), "target=android-35\n")
	write(t, filepath.Join(avds, "Pixel_9.avd", "config.ini"), "avd.ini.displayname=Pixel 9\nhw.lcd.width=720\nhw.lcd.height=1600\nhw.lcd.density=420\nhw.keyboard="+kb+"\nimage.sysdir.1=system-images/android-35/google_apis/arm64-v8a/\n")

	r := &androidRig{emu: &fakeEmu{t: t, streams: make(chan *fakeStream, 8), shots: make(chan []byte, 8)}}
	r.alive.Store(true)
	// The emulator's own panel, which the AVD's config gets wrong here.
	r.emu.status = pb{}.varint(3, 1).
		bytes(5, pb{}.bytes(1, pb{}.str(1, "hw.lcd.width").str(2, "1080"))).
		bytes(8, pb{}.str(1, "hw.lcd.height").str(2, "2400"))

	oldGOOS, oldBoot, oldConnect, oldAlive, oldStart, oldAdb := goos, bootShared, androidConnect, emulatorAlive, startProc, runAdb
	oldRetry, oldEvery := streamRetry, turnPollEvery
	goos = "darwin"
	streamRetry, turnPollEvery = 20*time.Millisecond, 10*time.Millisecond
	bootShared = func(_ context.Context, name string) (*running, error) {
		r.note(&r.boots, name)
		if r.bootErr != nil {
			return nil, r.bootErr
		}
		return &running{pid: 4242, avd: name, grpcPort: "1", token: "tok", serial: 5554}, nil
	}
	androidConnect = func(root string, run *running) (*controller, error) {
		if root != sdk || run.pid != 4242 {
			t.Errorf("connect %s %v", root, run)
		}
		return &controller{hc: &http.Client{Transport: r.emu}, base: "http://emulator.invalid", token: run.token}, nil
	}
	emulatorAlive = func(pid int) bool { return pid == 4242 && r.alive.Load() }
	startProc = func(bin string, args, env []string) (*toolProc, error) {
		if bin != filepath.Join(sdk, "platform-tools", "adb") || strings.Join(args, " ") != "-s emulator-5554 wait-for-device shell" {
			t.Errorf("spawn %s %v", bin, args)
		}
		inR, inW := io.Pipe()
		exit := make(chan struct{})
		go func() {
			sc := bufio.NewScanner(inR)
			for sc.Scan() {
				r.note(&r.shell, sc.Text())
			}
		}()
		var once sync.Once
		return &toolProc{
			stdin: inW, stdout: strings.NewReader(""), stderr: strings.NewReader(""),
			kill: func() { once.Do(func() { close(exit); _ = inR.Close() }) },
			wait: func() (int, bool) { <-exit; return -1, true },
		}, nil
	}
	runAdb = func(bin string, args ...string) (string, error) {
		r.note(&r.adb, filepath.Base(bin)+" "+strings.Join(args, " "))
		return "", nil
	}
	live := &Live{RTC: &fakeRTC{}}
	r.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		live.ServeHTTP(w, req, androidID, false, false)
	}))
	t.Cleanup(func() {
		r.srv.Close()
		goos, bootShared, androidConnect, emulatorAlive, startProc, runAdb = oldGOOS, oldBoot, oldConnect, oldAlive, oldStart, oldAdb
		streamRetry, turnPollEvery = oldRetry, oldEvery
	})
	return r
}

func (r *androidRig) dial(t *testing.T) *websocket.Conn {
	t.Helper()
	c, _, err := websocket.Dial(context.Background(), "ws"+strings.TrimPrefix(r.srv.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.CloseNow() })
	return c
}

func androidStatus(state string) string {
	return `{"type":"status","state":"` + state + `","udid":"` + androidID + `","name":"Pixel 9","mode":"jpeg"}`
}

// wantFrame checks a frame message is a real JPEG of w×h.
func wantFrame(t *testing.T, msg string, w, h int) {
	t.Helper()
	v, err := jsonx.Parse([]byte(msg))
	if err != nil {
		t.Fatal(err)
	}
	o, _ := jsonx.AsObject(v)
	if o.Val("type") != "frame" || o.Val("width") != float64(w) || o.Val("height") != float64(h) {
		t.Fatalf("frame %.200s", msg)
	}
	data, err := base64.StdEncoding.DecodeString(o.Val("data").(string))
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width != w || cfg.Height != h {
		t.Fatalf("jpeg %v %v", cfg, err)
	}
}

func hexOf(b []byte) string { return hex.EncodeToString(b) }

func floats(z float32) []byte {
	var out []byte
	for _, f := range []float32{0, 0, z} {
		out = binary.LittleEndian.AppendUint32(out, math.Float32bits(f))
	}
	return out
}

// G200: an Android emulator's screen on Go (createAndroidDriver).
func TestG200AndroidLive(t *testing.T) {
	r := newAndroidRig(t, false)
	c := r.dial(t)
	is(t, wsNext(t, c), androidStatus("booting"))
	s := r.emu.stream(t)
	is(t, strings.Join(r.emu.take(), "|"), "getStatus |streamScreenshot "+hexOf(imageRequest()))
	is(t, hexOf(imageRequest()), "080118f80a20f80a")
	is(t, strings.Join(r.got(&r.boots), "|"), "Pixel_9")

	// The display not up yet.
	s.send(pb{}.bytes(1, pb{}.varint(3, 4)))
	is(t, wsNext(t, c), androidStatus("waiting"))
	s.send(shotMsg(0, 4, 8))
	is(t, wsNext(t, c), `{"type":"viewport","width":411,"height":914,"pixelWidth":4,"pixelHeight":8}`)
	is(t, wsNext(t, c), androidStatus("live"))
	wantFrame(t, wsNext(t, c), 4, 8)
	// The client asks again: the frame it has.
	wsSend(t, c, `{"type":"frame"}`)
	wantFrame(t, wsNext(t, c), 4, 8)

	// A touch: the picture's fraction as the panel's pixels.
	wsSend(t, c, `{"type":"touch","phase":"down","x":0.5,"y":0.5}`)
	wsSend(t, c, `{"type":"touch","phase":"move","x":0.5,"y":0.5,"x2":0,"y2":1}`)
	wsSend(t, c, `{"type":"touch","phase":"up","x":0.5,"y":0.5}`)
	eventuallyLive(t, func() bool { return r.emu.count() >= 3 })
	is(t, strings.Join(r.emu.take(), "|"), strings.Join([]string{
		"sendTouch 0a0b089c0410b0092080083801",
		"sendTouch " + hexOf(pb{}.bytes(1, touchMsg(540, 1200, 0, 1024)).bytes(1, touchMsg(0, 2399, 1, 1024))),
		// The second finger lifts too.
		"sendTouch " + hexOf(pb{}.bytes(1, touchMsg(540, 1200, 0, 0)).bytes(1, touchMsg(0, 0, 1, 0))),
	}, "|"))

	// No hardware keyboard: keys, buttons and the paste go through adb's shell.
	wsSend(t, c, `{"type":"key","usage":4,"phase":"press","mods":[225]}`)
	wsSend(t, c, `{"type":"key","usage":4,"phase":"up"}`)
	wsSend(t, c, `{"type":"key","usage":40,"phase":"down"}`)
	wsSend(t, c, `{"type":"button","name":"back"}`)
	wsSend(t, c, `{"type":"button","name":"switcher","phase":"up"}`)
	wsSend(t, c, `{"type":"button"}`)
	wsSend(t, c, `{"type":"text","text":"hi"}`)
	eventuallyLive(t, func() bool { return len(r.got(&r.shell)) >= 5 })
	is(t, strings.Join(r.got(&r.shell), "|"), "input keycombination 59 29|input keyevent 66|input keyevent 4|input keyevent 3|input keyevent 279")
	is(t, strings.Join(r.emu.take(), "|"), "setClipboard "+hexOf(pb{}.str(1, "hi")))

	wsSend(t, c, `{"type":"appearance","value":"dark"}`)
	wsSend(t, c, `{"type":"shake"}`)
	eventuallyLive(t, func() bool { return len(r.got(&r.adb)) == 1 })
	is(t, r.got(&r.adb)[0], "adb -s emulator-5554 shell cmd uimode night yes")

	// A turn left: the emulator turns, and the picture is asked for until it shows the turn.
	r.emu.shots <- shotMsg(1, 8, 4)
	wsSend(t, c, `{"type":"rotate","dir":"left"}`)
	is(t, wsNext(t, c), `{"type":"viewport","width":914,"height":411,"pixelWidth":8,"pixelHeight":4}`)
	wantFrame(t, wsNext(t, c), 8, 4)
	is(t, strings.Join(r.emu.take(), "|"), strings.Join([]string{
		"setPhysicalModel " + hexOf(pb{}.varint(1, 1).bytes(3, pb{}.bytes(1, floats(90)))),
		"getScreenshot " + hexOf(imageRequest()),
	}, "|"))
	// Turned: touches turn back to the panel's pixels.
	wsSend(t, c, `{"type":"touch","phase":"down","x":0.25,"y":0.5}`)
	eventuallyLive(t, func() bool { return r.emu.count() == 1 })
	is(t, r.emu.take()[0], "sendTouch "+hexOf(pb{}.bytes(1, touchMsg(540, 600, 0, 1024))))
	// A phone never turns upside down: left again is back to portrait past it.
	wsSend(t, c, `{"type":"rotate","dir":"left"}`)
	eventuallyLive(t, func() bool { return r.emu.count() >= 1 })
	is(t, r.emu.take()[0], "setPhysicalModel "+hexOf(pb{}.varint(1, 1).bytes(3, pb{}.bytes(1, floats(-90)))))
	// A frame still in portrait while the turn goes on is dropped.
	s.send(shotMsg(0, 4, 8))
	// The stream ends while the emulator runs: it is asked for again.
	s.end("0")
	s2 := r.emu.stream(t)
	r.emu.take()
	s2.send(shotMsg(3, 8, 4))
	// The same size the other way round: no new viewport (as Node's), just the frame.
	wantFrame(t, wsNext(t, c), 8, 4)

	// The emulator gone: the stream's end says so.
	r.alive.Store(false)
	s2.end("14")
	is(t, wsNext(t, c), androidStatus("gone"))
}

func TestG200AndroidKeyboardAndErrors(t *testing.T) {
	r := newAndroidRig(t, true)
	c := r.dial(t)
	is(t, wsNext(t, c), androidStatus("booting"))
	s := r.emu.stream(t)
	r.emu.take()
	s.send(shotMsg(0, 4, 8))
	wsNext(t, c)
	wsNext(t, c)
	wsNext(t, c)
	// A hardware keyboard: USB key events through gRPC, modifiers around the key.
	wsSend(t, c, `{"type":"key","usage":4,"phase":"press","mods":[225,224]}`)
	wsSend(t, c, `{"type":"key","usage":5,"phase":"down"}`)
	wsSend(t, c, `{"type":"key","usage":5,"phase":"up","mods":[225]}`)
	wsSend(t, c, `{"type":"key","usage":70000}`)
	key := func(usage, ev int64) string {
		return "sendKey " + hexOf(pb{}.varint(2, ev).varint(3, usbPage|usage))
	}
	eventuallyLive(t, func() bool { return r.emu.count() >= 8 })
	time.Sleep(50 * time.Millisecond) // the out-of-range key sends nothing
	is(t, strings.Join(r.emu.take(), "|"), strings.Join([]string{
		key(225, keydown), key(224, keydown), key(4, keypress), key(224, keyup), key(225, keyup),
		key(5, keydown),
		key(5, keyup), key(225, keyup),
	}, "|"))
	if len(r.got(&r.shell)) != 0 {
		t.Fatal(r.got(&r.shell))
	}
	// Android Studio's emulator refuses the stream.
	r.emu.trailersOnly = "16"
	s.end("14")
	is(t, wsNext(t, c), `{"type":"status","state":"error","udid":"`+androidID+`","name":"Pixel 9","mode":"jpeg","error":"`+studioMessage+`"}`)
	c.Close(websocket.StatusNormalClosure, "")

	// A boot that fails.
	r.bootErr = errors.New("The emulator exited")
	c2 := r.dial(t)
	is(t, wsNext(t, c2), androidStatus("booting"))
	is(t, wsNext(t, c2), `{"type":"status","state":"error","udid":"`+androidID+`","name":"Pixel 9","mode":"jpeg","error":"The emulator exited"}`)

	// No such AVD, no SDK.
	os.RemoveAll(filepath.Join(os.Getenv("ANDROID_AVD_HOME"), "Pixel_9.avd"))
	c3 := r.dial(t)
	is(t, wsNext(t, c3), `{"type":"status","state":"error","udid":"`+androidID+`","name":"","mode":"jpeg","error":"No Android Virtual Device named Pixel_9"}`)
	t.Setenv("ANDROID_HOME", t.TempDir())
	c4 := r.dial(t)
	is(t, wsNext(t, c4), `{"type":"status","state":"error","udid":"`+androidID+`","name":"","mode":"jpeg","error":"No Android SDK with an emulator on this computer"}`)
}

// G200: the boot route on Go's own map once the live view is Go's.
func TestG200OwnBoot(t *testing.T) {
	old := bootShared
	defer func() { bootShared = old }()
	var mu sync.Mutex
	var names []string
	bootShared = func(_ context.Context, name string) (*running, error) {
		mu.Lock()
		names = append(names, name)
		mu.Unlock()
		if name == "Bad" {
			return nil, errors.New("Timed out waiting for Android to boot")
		}
		return &running{}, nil
	}
	reg := router.New("")
	Register(reg, OwnBoot)
	for _, c := range []struct{ target, want string }{
		{"/api/simulators/android:Pixel_9/boot", `200 {"ok":true}`},
		{"/api/simulators/android:Bad/boot", `500 {"error":"Timed out waiting for Android to boot"}`},
	} {
		rec, err := routetest.Do(t, reg, "POST", c.target, "")
		if err != nil {
			t.Fatal(err)
		}
		is(t, strconv.Itoa(rec.Code)+" "+strings.TrimSpace(rec.Body.String()), c.want)
	}
	is(t, strings.Join(names, "|"), "Pixel_9|Bad")

	// The real map: one boot per AVD, gone once it settles.
	bootShared = old
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", t.TempDir())
	for _, k := range []string{"ANDROID_HOME", "ANDROID_SDK_ROOT"} {
		t.Setenv(k, "")
	}
	oldGOOS := goos
	goos = "linux"
	defer func() { goos = oldGOOS }()
	if _, err := bootShared(context.Background(), "X"); err == nil || err.Error() != "No Android SDK with an emulator on this computer" {
		t.Fatal(err)
	}
	if isBooting("X") {
		t.Fatal("still booting")
	}
	args := jsonx.NewObject()
	args.Set("name", "X")
	j, _ := OwnBoot(context.Background(), "join", args)
	is(t, jsonx.MarshalString(j), `{"joined":true,"error":"No Android SDK with an emulator on this computer"}`)
}

func TestG200Proto(t *testing.T) {
	img, err := decodeImage(shotMsg(3, 2, 1))
	if err != nil || img.rotation != "REVERSE_LANDSCAPE" || img.width != 2 || img.height != 1 || len(img.image) != 8 {
		t.Fatal(img, err)
	}
	// No rotation message: none; an unknown one: none.
	if img, _ := decodeImage(pb{}.bytes(1, pb{}.varint(3, 1))); img.rotation != "" {
		t.Fatal(img.rotation)
	}
	if img, _ := decodeImage(pb{}.bytes(1, pb{}.bytes(2, pb{}.varint(1, 9)))); img.rotation != "" {
		t.Fatal(img.rotation)
	}
	if _, err := decodeImage([]byte{0x0a, 0x05}); err == nil {
		t.Fatal("short message")
	}
	cfg, err := statusConfig(pb{}.bytes(5, pb{}.bytes(1, pb{}.str(1, "a").str(2, "1")).bytes(1, pb{}.str(1, "b").str(2, "2"))).bytes(8, pb{}.str(1, "b").str(2, "3")))
	if err != nil || cfg["a"] != "1" || cfg["b"] != "3" {
		t.Fatal(cfg, err)
	}
	for usage, want := range map[float64]float64{4: 29, 29: 54, 30: 8, 38: 16, 39: 7, 58: 131, 69: 142, 82: 19, 231: 118} {
		if got, ok := androidKeycode(usage); !ok || got != want {
			t.Fatal(usage, got)
		}
	}
	if _, ok := androidKeycode(50); ok {
		t.Fatal("50")
	}
	// A negative int32 is ten bytes, as protobuf writes it.
	if b := (pb{}).varint(1, -1); len(b) != 11 {
		t.Fatal(len(b))
	}
	is(t, grpcMessage(&grpcError{code: 7, msg: "x"}), studioMessage)
	is(t, grpcMessage(&grpcError{code: 14, msg: "unavailable"}), "unavailable")
}
