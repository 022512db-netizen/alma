//go:build !windows

package simulators

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// fakeEmulator leaves its discovery file (the gRPC port from
// $HOME/grpc-port) and sleeps as the emulator would run; AVDs named Crash*
// and Quit exit early.
const fakeEmulator = `#!/bin/sh
echo "$* sdk=$ANDROID_SDK_ROOT home=$ANDROID_HOME" >> "$HOME/emulator-calls"
case "$2" in
Crash) echo 'emulator: INFO | starting'; echo 'emulator: ERROR | x86 emulation needs HAXM'; echo 'emulator: FATAL | boom' >&2; exit 1 ;;
Quit) exit 3 ;;
esac
d="$HOME/Library/Caches/TemporaryItems/avd/running"
mkdir -p "$d"
printf 'avd.name=%s\ngrpc.port=%s\ngrpc.token=tok-%s\nport.serial=5554\n' "$2" "$(cat "$HOME/grpc-port")" "$2" > "$d/pid_$$.ini"
exec sleep 30
`

// grpcFake is the emulator's EmulatorController over h2c.
type grpcFake struct {
	mu        sync.Mutex
	calls     []string
	notBooted int  // getStatus answers booted=false this many times
	never     bool // never booted
	vmFails   bool
	kill      func() // setVmState's shutdown
}

func (g *grpcFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	g.mu.Lock()
	method := strings.TrimPrefix(r.URL.Path, grpcService)
	g.calls = append(g.calls, method+" "+r.Header.Get("Authorization")+" "+r.Header.Get("Content-Type")+" "+r.Proto)
	w.Header().Set("Content-Type", "application/grpc")
	w.Header().Set("Trailer", "Grpc-Status, Grpc-Message")
	var msg []byte
	status, text := "0", ""
	switch method {
	case "getStatus":
		if string(body) != "\x00\x00\x00\x00\x00" {
			status, text = "13", "bad request"
		} else if g.never || g.notBooted > 0 {
			g.notBooted--
			msg = []byte{0x0a, 0x02, 'v', '1', 0x18, 0x00} // version, booted=false
		} else {
			msg = []byte{0x0a, 0x02, 'v', '1', 0x18, 0x01, 0x25, 1, 2, 3, 4}
		}
	case "setVmState":
		if string(body) != "\x00\x00\x00\x00\x02\x08\x05" {
			status, text = "13", "bad request"
		} else if g.vmFails {
			status, text = "14", "unavailable"
		} else if g.kill != nil {
			g.kill()
		}
	default:
		status, text = "12", "unimplemented"
	}
	g.mu.Unlock()
	if status == "0" {
		frame := []byte{0, 0, 0, 0, byte(len(msg))}
		w.Write(append(frame, msg...))
	}
	w.Header().Set("Grpc-Status", status)
	w.Header().Set("Grpc-Message", text)
}

func (g *grpcFake) take() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := strings.Join(g.calls, " | ")
	g.calls = nil
	return out
}

type bootLog struct {
	mu     sync.Mutex
	ops    []string
	answer func(op string, args *jsonx.Object) (*jsonx.Object, error)
}

func (b *bootLog) bridge(_ context.Context, op string, args *jsonx.Object) (*jsonx.Object, error) {
	b.mu.Lock()
	b.ops = append(b.ops, op+" "+jsonx.MarshalString(args))
	b.mu.Unlock()
	if b.answer != nil {
		return b.answer(op, args)
	}
	o := jsonx.NewObject()
	if op == "join" {
		o.Set("joined", false)
		o.Set("token", "t1")
	}
	return o, nil
}

func (b *bootLog) take() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := strings.Join(b.ops, " | ")
	b.ops = nil
	return out
}

func TestAndroidBootShutdown(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("TMPDIR", t.TempDir())
	for _, k := range []string{"ANDROID_HOME", "ANDROID_SDK_ROOT", "ANDROID_AVD_HOME", "ANDROID_USER_HOME", "ANDROID_EMULATOR_HOME", "XDG_RUNTIME_DIR"} {
		t.Setenv(k, "")
	}
	old := []any{goos, pollEvery, bootTimeoutAndroid, discoveryTimeout, stopTimeout}
	goos, pollEvery = "darwin", 20*time.Millisecond
	bootTimeoutAndroid, discoveryTimeout, stopTimeout = 3*time.Second, 3*time.Second, 3*time.Second
	defer func() {
		goos, pollEvery = old[0].(string), old[1].(time.Duration)
		bootTimeoutAndroid, discoveryTimeout, stopTimeout = old[2].(time.Duration), old[3].(time.Duration), old[4].(time.Duration)
	}()

	g := &grpcFake{}
	srv := httptest.NewUnstartedServer(g)
	srv.Config.Protocols = new(http.Protocols)
	srv.Config.Protocols.SetHTTP1(true)
	srv.Config.Protocols.SetUnencryptedHTTP2(true)
	srv.Start()
	defer srv.Close()
	_, port, _ := net.SplitHostPort(srv.Listener.Addr().String())
	write(t, filepath.Join(home, "grpc-port"), port)

	running := filepath.Join(home, "Library", "Caches", "TemporaryItems", "avd", "running")
	pids := func() []int {
		var out []int
		entries, _ := os.ReadDir(running)
		for _, e := range entries {
			if m := pidFile.FindStringSubmatch(e.Name()); m != nil {
				n, _ := strconv.Atoi(m[1])
				out = append(out, n)
			}
		}
		return out
	}
	defer func() {
		for _, p := range pids() {
			syscall.Kill(p, syscall.SIGKILL)
		}
	}()
	g.kill = func() {
		for _, p := range pids() {
			syscall.Kill(p, syscall.SIGTERM)
		}
	}

	b := &bootLog{}
	reg := router.New("")
	Register(reg, b.bridge)
	do := func(target string) string {
		t.Helper()
		rec, err := routetest.Do(t, reg, "POST", target, "")
		if err != nil {
			t.Fatalf("%s: %v", target, err)
		}
		return strconv.Itoa(rec.Code) + " " + strings.TrimSpace(rec.Body.String())
	}
	check := func(target, want, wantOps, wantGRPC string) {
		t.Helper()
		if got := do(target); got != want {
			t.Fatalf("%s = %s, want %s", target, got, want)
		}
		if got := b.take(); got != wantOps {
			t.Fatalf("%s bridge = %s, want %s", target, got, wantOps)
		}
		if got := g.take(); got != wantGRPC {
			t.Fatalf("%s grpc = %s, want %s", target, got, wantGRPC)
		}
	}
	join := func(name string) string { return `join {"name":"` + name + `"}` }
	release := func(name, err string) string {
		e := "null"
		if err != "" {
			e = jsonx.MarshalString(err)
		}
		return `release {"name":"` + name + `","token":"t1","error":` + e + `}`
	}

	check("/api/simulators/android:Pixel/boot", `500 {"error":"No Android SDK with an emulator on this computer"}`,
		join("Pixel")+" | "+release("Pixel", "No Android SDK with an emulator on this computer"), "")
	check("/api/simulators/android:Pixel/shutdown", `200 {"ok":true}`, "", "")

	sdk := filepath.Join(home, "Library", "Android", "sdk")
	write(t, filepath.Join(sdk, "emulator", "emulator"), fakeEmulator)
	check("/api/simulators/android:Pixel/boot", `500 {"error":"No Android Virtual Device named Pixel"}`,
		join("Pixel")+" | "+release("Pixel", "No Android Virtual Device named Pixel"), "")

	avd := filepath.Join(home, ".android", "avd")
	for _, n := range []string{"Pixel", "Crash", "Quit"} {
		write(t, filepath.Join(avd, n+".avd", "config.ini"), "")
	}
	// No proto: the emulator starts, then the controller is "too old".
	check("/api/simulators/android:Pixel/boot", `500 {"error":"`+tooOld+`"}`, join("Pixel")+" | "+release("Pixel", tooOld), "")
	write(t, filepath.Join(sdk, "emulator", "lib", "emulator_controller.proto"), "syntax = \"proto3\";\npackage android.emulation.control;\nservice Other {}\n")
	check("/api/simulators/android:Pixel/boot", `500 {"error":"`+noController+`"}`, join("Pixel")+" | "+release("Pixel", noController), "")
	write(t, filepath.Join(sdk, "emulator", "lib", "emulator_controller.proto"), "syntax = \"proto3\";\n  package android.emulation.control;\nservice EmulatorController {\n}\n")

	// Running already (one spawn above): getStatus until booted.
	g.notBooted = 2
	status := "getStatus Bearer tok-Pixel application/grpc HTTP/2.0"
	check("/api/simulators/android:Pixel/boot", `200 {"ok":true}`, join("Pixel")+" | "+release("Pixel", ""), status+" | "+status+" | "+status)
	calls, _ := os.ReadFile(filepath.Join(home, "emulator-calls"))
	if got := strings.TrimSpace(string(calls)); got != "-avd Pixel -no-window -no-audio -no-boot-anim -grpc-use-token -feature -Vulkan sdk="+sdk+" home="+sdk {
		t.Fatalf("emulator calls = %q", got)
	}
	if b, err := os.ReadFile(filepath.Join(os.Getenv("TMPDIR"), "alma-emulator-Pixel.log")); err != nil || len(b) != 0 {
		t.Fatalf("log = %q %v", b, err)
	}

	// Shut down through setVmState; then the pid is gone.
	pid := pids()[0]
	check("/api/simulators/android:Pixel/shutdown", `200 {"ok":true}`, "", "setVmState Bearer tok-Pixel application/grpc HTTP/2.0")
	if alive(strconv.Itoa(pid)) {
		t.Fatal("still running")
	}
	os.RemoveAll(running)

	// A fresh boot that never finishes: the timeout, then setVmState
	// failing falls back to SIGTERM.
	g.never = true
	bootTimeoutAndroid = 300 * time.Millisecond
	got := do("/api/simulators/android:Pixel/boot")
	b.take()
	g.take()
	if got != `500 {"error":"Timed out waiting for Android to boot"}` {
		t.Fatal(got)
	}
	g.vmFails = true
	check("/api/simulators/android:Pixel/shutdown", `200 {"ok":true}`, "", "setVmState Bearer tok-Pixel application/grpc HTTP/2.0")
	g.never, g.vmFails = false, false
	os.RemoveAll(running)

	// The emulator exits before it is discovered.
	check("/api/simulators/android:Crash/boot", `500 {"error":"x86 emulation needs HAXM emulator: FATAL | boom"}`,
		join("Crash")+" | "+release("Crash", "x86 emulation needs HAXM emulator: FATAL | boom"), "")
	check("/api/simulators/android:Quit/boot", `500 {"error":"The emulator exited with 3"}`,
		join("Quit")+" | "+release("Quit", "The emulator exited with 3"), "")

	// A boot the live view started is joined, not repeated.
	b.answer = func(op string, _ *jsonx.Object) (*jsonx.Object, error) {
		o := jsonx.NewObject()
		o.Set("joined", true)
		return o, nil
	}
	check("/api/simulators/android:Pixel/boot", `200 {"ok":true}`, join("Pixel"), "")
	b.answer = func(op string, _ *jsonx.Object) (*jsonx.Object, error) {
		o := jsonx.NewObject()
		o.Set("joined", true)
		o.Set("error", "Timed out waiting for the emulator to start")
		return o, nil
	}
	check("/api/simulators/android:Pixel/boot", `500 {"error":"Timed out waiting for the emulator to start"}`, join("Pixel"), "")
	b.answer = func(string, *jsonx.Object) (*jsonx.Object, error) { return nil, errors.New("bridge down") }
	if _, err := routetest.Do(t, reg, "POST", "/api/simulators/android:Pixel/boot", ""); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("bridge down: %v", err)
	}
	if n := len(strings.Split(strings.TrimSpace(string(mustRead(t, filepath.Join(home, "emulator-calls")))), "\n")); n != 4 {
		t.Fatalf("spawns = %d, want 4", n)
	}
}

func mustRead(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestTailAndBooted(t *testing.T) {
	dir := t.TempDir()
	for _, c := range []struct{ log, want string }{
		{"", ""},
		{"INFO ok\nerror: one\nWARN\n", ": one"},
		{"a ERROR | first\r\nb Fatal x\nc error: third\n", "x c error: third"},
		{"x ERROR y FATAL | z\n", "y FATAL | z"},
		{"ERROR\n", ""},
	} {
		p := filepath.Join(dir, "log")
		os.WriteFile(p, []byte(c.log), 0o644)
		if got := tail(p); got != c.want {
			t.Errorf("tail(%q) = %q, want %q", c.log, got, c.want)
		}
	}
	if tail(filepath.Join(dir, "missing")) != "" {
		t.Fatal("missing log")
	}
	for _, c := range []struct {
		msg  []byte
		want bool
		ok   bool
	}{{nil, false, true}, {[]byte{0x18, 1}, true, true}, {[]byte{0x18, 0x80, 0x01}, true, true}, {[]byte{0x18}, false, false}, {[]byte{0x1a, 5, 1}, false, false}, {[]byte{0x0b}, false, false}} {
		got, err := booted(c.msg)
		if got != c.want || (err == nil) != c.ok {
			t.Errorf("booted(%x) = %v %v", c.msg, got, err)
		}
	}
}
