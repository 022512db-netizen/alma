package simulators

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

const fakeXcrun = `#!/bin/sh
[ "$1" = simctl ] || exit 9
shift
echo "$*" >> "$HOME/calls"
case "$1" in
list) [ -f "$HOME/sim.json" ] || { echo 'xcrun: error: no simctl' >&2; exit 72; }; cat "$HOME/sim.json" ;;
boot) case "$2" in
  *A) echo 'Unable to boot device in current state: Booted' >&2; exit 149 ;;
  *B) echo '  broken  ' >&2; exit 1 ;;
  *C) exit 3 ;;
  esac ;;
bootstatus) ;;
shutdown) case "$2" in *A) echo 'Unable to shutdown device in current state: Shutdown' >&2; exit 149 ;; esac ;;
esac
`

func write(t *testing.T, p, s string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(s), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestB60(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell-script xcrun")
	}
	home, bin := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	for _, k := range []string{"ANDROID_HOME", "ANDROID_SDK_ROOT", "ANDROID_AVD_HOME", "ANDROID_USER_HOME", "ANDROID_EMULATOR_HOME", "XDG_RUNTIME_DIR"} {
		t.Setenv(k, "")
	}
	old := goos
	goos = "darwin"
	defer func() { goos = old }()
	write(t, filepath.Join(bin, "xcrun"), fakeXcrun)
	reg := router.New("")
	Register(reg, nil)
	do := func(method, target string) (int, string) {
		t.Helper()
		rec, err := routetest.Do(t, reg, method, target, "")
		if err != nil {
			t.Fatal(err)
		}
		return rec.Code, strings.TrimSpace(rec.Body.String())
	}
	if _, got := do("GET", "/api/simulators"); got != `{"devices":[]}` {
		t.Fatal(got)
	}
	write(t, filepath.Join(home, "sim.json"), `{"devices":{
	  "com.apple.CoreSimulator.SimRuntime.iOS-17-5":[{"udid":"U1","name":"iPhone 15","state":"Shutdown"}],
	  "com.apple.CoreSimulator.SimRuntime.watchOS-10-0":[{"udid":"W","name":"Watch","state":"Booted"}],
	  "com.apple.CoreSimulator.SimRuntime.iOS-26-3":[
	    {"udid":"U2","name":"Zed","state":"Shutdown","deviceTypeIdentifier":"com.apple.iPad-Pro"},
	    {"udid":"U3","name":"alpha","state":"Shutdown","deviceTypeIdentifier":null},
	    {"udid":"U4","name":"iPhone 17","state":"Booted"}]}}`)
	// An AVD, a running one (this test's pid) and one without an SDK yet.
	avd := filepath.Join(home, ".android", "avd")
	write(t, filepath.Join(avd, "Pixel_9.ini"), "path="+filepath.Join(avd, "Pixel_9.avd")+"\ntarget=android-35\n")
	write(t, filepath.Join(avd, "Pixel_9.avd", "config.ini"), "hw.lcd.width = 1080\r\nhw.lcd.height=2424\nhw.lcd.density=420\n")
	write(t, filepath.Join(avd, "Tab.ini"), "")
	write(t, filepath.Join(avd, "Tab.avd", "config.ini"), "image.sysdir.1=system-images/android-99/x/\nhw.lcd.width=2560\nhw.lcd.height=1600\nhw.lcd.density=320\navd.ini.displayname=My Tab\n")
	write(t, filepath.Join(avd, "bad name.ini"), "")
	write(t, filepath.Join(avd, "Gone.ini"), "")
	running := filepath.Join(home, "Library", "Caches", "TemporaryItems", "avd", "running")
	write(t, filepath.Join(running, "pid_"+strconv.Itoa(os.Getpid())+".ini"), "avd.name=Tab\ngrpc.port=8554\n")
	write(t, filepath.Join(running, "pid_99999999999.ini"), "avd.name=Pixel_9\ngrpc.port=8554\n")
	ios := `{"udid":"U4","name":"iPhone 17","state":"Booted","runtime":"iOS 26.3","family":"iPhone","platform":"ios"},` +
		`{"udid":"U3","name":"alpha","state":"Shutdown","runtime":"iOS 26.3","family":"other","platform":"ios"},` +
		`{"udid":"U2","name":"Zed","state":"Shutdown","runtime":"iOS 26.3","family":"iPad","platform":"ios"},` +
		`{"udid":"U1","name":"iPhone 15","state":"Shutdown","runtime":"iOS 17.5","family":"iPhone","platform":"ios"}`
	if _, got := do("GET", "/api/simulators"); got != `{"devices":[`+ios+`]}` {
		t.Fatal(got)
	}
	write(t, filepath.Join(home, "Library", "Android", "sdk", "emulator", "emulator"), "")
	android := `{"udid":"android:Tab","name":"My Tab","state":"Booted","runtime":"Android API 99","family":"Android","platform":"android","tablet":true},` +
		`{"udid":"android:Pixel_9","name":"Pixel 9","state":"Shutdown","runtime":"Android 15","family":"Android","platform":"android","tablet":false}`
	if _, got := do("GET", "/api/simulators"); got != `{"devices":[`+ios+`,`+android+`]}` {
		t.Fatal(got)
	}
	os.Remove(filepath.Join(home, "sim.json"))
	if _, got := do("GET", "/api/simulators"); got != `{"devices":[`+android+`]}` {
		t.Fatal(got)
	}

	u := func(c string) string { return strings.Repeat("0", 35) + c }
	os.Remove(filepath.Join(home, "calls"))
	for _, c := range []struct{ target, want string }{
		{"/api/simulators/xyz/boot", `400 {"error":"bad request"}`},
		{"/api/simulators/" + u("0") + "/reboot", `400 {"error":"bad request"}`},
		{"/api/simulators/" + u("0") + "/boot", `200 {"ok":true}`},
		{"/api/simulators/" + u("A") + "/boot", `200 {"ok":true}`},
		{"/api/simulators/" + u("B") + "/boot", `500 {"error":"broken"}`},
		{"/api/simulators/" + u("C") + "/boot", `500 {"error":"Command failed: xcrun simctl boot ` + u("C") + `"}`},
		{"/api/simulators/" + u("A") + "/shutdown", `200 {"ok":true}`},
		{"/api/simulators/" + u("0") + "/shutdown", `200 {"ok":true}`},
	} {
		code, body := do("POST", c.target)
		if got := strconv.Itoa(code) + " " + body; got != c.want {
			t.Errorf("%s: %s", c.target, got)
		}
	}
	calls, _ := os.ReadFile(filepath.Join(home, "calls"))
	want := "boot " + u("0") + "\nbootstatus " + u("0") + " -b\nboot " + u("A") + "\nbootstatus " + u("A") + " -b\nboot " + u("B") + "\nboot " + u("C") + "\nshutdown " + u("A") + "\nshutdown " + u("0") + "\n"
	if string(calls) != want {
		t.Fatalf("calls:\n%s", calls)
	}
	if _, err := routetest.Do(t, reg, "POST", "/api/simulators/android:Tab/boot", ""); !errors.Is(err, httpx.ErrDefer) {
		t.Fatal(err)
	}
}
