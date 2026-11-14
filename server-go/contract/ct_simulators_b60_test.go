//go:build contract

package contract

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// TestCtSimulatorsB60 runs GET /api/simulators and POST
// /api/simulators/:udid/:action (B60) against a fake xcrun in the
// sandbox's ghbin and fake AVDs in the sandbox HOME (one "running": its
// discovery file names this test's pid). No real simulator is touched.
func TestCtSimulatorsB60(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("simctl is macOS-only")
	}
	c := newClient(t)
	home := ctSandboxHome(t, c)
	sb := b33Sandbox(t)
	b33WriteExec(t, filepath.Join(sb, "ghbin", "xcrun"), `#!/bin/sh
[ "$1" = simctl ] || exit 9
shift
echo "$*" >> "$HOME/b60-calls"
case "$1" in
list) [ -f "$HOME/b60-sim.json" ] || { echo 'xcrun: error: no simctl' >&2; exit 72; }; cat "$HOME/b60-sim.json" ;;
boot) case "$2" in
  *A) echo 'Unable to boot device in current state: Booting' >&2; exit 149 ;;
  *B) printf '  broken \n' >&2; exit 1 ;;
  *C) exit 3 ;;
  *D) echo '   ' >&2; exit 3 ;;
  esac ;;
bootstatus) case "$2" in *E) echo 'timed out' >&2; exit 2 ;; esac ;;
shutdown) case "$2" in
  *A) echo 'Unable to shutdown device in current state: Shutdown' >&2; exit 149 ;;
  *B) echo 'Invalid device: x' >&2; exit 164 ;;
  esac ;;
esac
`)
	put := func(p, s string) {
		t.Helper()
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	calls := filepath.Join(home, "b60-calls")
	sim := filepath.Join(home, "b60-sim.json")
	avd := filepath.Join(home, ".android")
	sdk := filepath.Join(home, "Library", "Android")
	running := filepath.Join(home, "Library", "Caches", "TemporaryItems", "avd")
	t.Cleanup(func() {
		for _, p := range []string{calls, sim, avd, sdk, running} {
			os.RemoveAll(p)
		}
	})
	n := newB22Norm()
	n.sub(home, "<home>")
	var lines []string
	get := func(name string) {
		t.Helper()
		r := c.get("/api/simulators")
		lines = append(lines, name+": "+strconv.Itoa(r.Status)+" "+strings.TrimSpace(n.str(string(r.Body))))
	}

	get("no simctl, no sdk")
	put(sim, `{"devices":{
	  "com.apple.CoreSimulator.SimRuntime.iOS-17-5":[{"udid":"U1","name":"iPhone 15","state":"Shutdown","deviceTypeIdentifier":"com.apple.CoreSimulator.SimDeviceType.iPhone-15"}],
	  "com.apple.CoreSimulator.SimRuntime.watchOS-10-0":[{"udid":"W","name":"Watch","state":"Booted"}],
	  "com.apple.CoreSimulator.SimRuntime.iOS-26-3":[
	    {"udid":"U2","name":"Zed","state":"Shutdown","deviceTypeIdentifier":"com.apple.iPad-Pro"},
	    {"udid":"U3","name":"alpha","state":"Shutdown","deviceTypeIdentifier":null},
	    {"udid":"U5","name":"Alpha","state":"Shutdown"},
	    {"udid":"U4","name":"iPhone 17","state":"Booted","extra":1}],
	  "com.apple.CoreSimulator.SimRuntime.iOS-9-10":[{"udid":"U6","name":"old","state":"Creating","isAvailable":true}]}}`)
	get("ios only")
	put(sim, `{"devices":[]}`)
	get("ios, array devices")
	put(sim, `not json`)
	get("ios, bad json")
	put(sim, `{"devices":{"com.apple.CoreSimulator.SimRuntime.iOS-18-0":[{"udid":"U7","name":"iPad mini","state":"Booted"}]}}`)

	avdHome := filepath.Join(avd, "avd")
	put(filepath.Join(avdHome, "Pixel_9.ini"), "path="+filepath.Join(avdHome, "Pixel_9.avd")+"\ntarget=android-35\n")
	put(filepath.Join(avdHome, "Pixel_9.avd", "config.ini"), "hw.lcd.width = 1080\r\nhw.lcd.height=2424\nhw.lcd.density=420\n")
	put(filepath.Join(avdHome, "Tab.ini"), "path=/nonexistent-b60\n")
	put(filepath.Join(avdHome, "Tab.avd", "config.ini"), "image.sysdir.1=system-images/android-99/x/\nhw.lcd.width=2560\nhw.lcd.height=1600\nhw.lcd.density=320\navd.ini.displayname=My Tab\n")
	put(filepath.Join(avdHome, "Small_Tab.ini"), "target=android-34\n")
	put(filepath.Join(avdHome, "Small_Tab.avd", "config.ini"), "image.sysdir.1=\nhw.lcd.width=0x5A0\nhw.lcd.height=\nhw.lcd.density=240\n")
	put(filepath.Join(avdHome, "bad name.ini"), "")
	put(filepath.Join(avdHome, "bad name.avd", "config.ini"), "")
	put(filepath.Join(avdHome, "Gone.ini"), "")
	put(filepath.Join(avdHome, "notes.txt"), "")
	get("avds, no sdk")
	put(filepath.Join(sdk, "sdk", "emulator", "emulator"), "")
	get("avds, sdk")
	run := filepath.Join(running, "running")
	put(filepath.Join(run, "pid_"+strconv.Itoa(os.Getpid())+".ini"), "avd.name=Tab\ngrpc.port=8554\n")
	put(filepath.Join(run, "pid_99999999999.ini"), "avd.name=Pixel_9\ngrpc.port=8554\n")
	put(filepath.Join(run, "pid_1.ini"), "avd.name=Small_Tab\ngrpc.port=0\n")
	get("one running")

	u := func(s string) string { return strings.Repeat("a", 35) + s }
	os.Remove(calls)
	for _, s := range []struct{ name, path string }{
		{"bad id", "/api/simulators/xyz/boot"},
		{"bad action", "/api/simulators/" + u("0") + "/reboot"},
		{"lower/upper hex", "/api/simulators/" + strings.Repeat("F", 35) + "f/boot"},
		{"boot", "/api/simulators/" + u("0") + "/boot"},
		{"boot booting", "/api/simulators/" + u("A") + "/boot"},
		{"boot stderr", "/api/simulators/" + u("B") + "/boot"},
		{"boot silent fail", "/api/simulators/" + u("C") + "/boot"},
		{"boot blank stderr", "/api/simulators/" + u("D") + "/boot"},
		{"bootstatus fail", "/api/simulators/" + u("E") + "/boot"},
		{"shutdown", "/api/simulators/" + u("0") + "/shutdown"},
		{"shutdown already", "/api/simulators/" + u("A") + "/shutdown"},
		{"shutdown fails", "/api/simulators/" + u("B") + "/shutdown"},
		{"android bad name", "/api/simulators/android:a%20b/boot"},
		{"android bad action", "/api/simulators/android:Tab/wipe"},
	} {
		r := c.post(s.path, map[string]any{})
		lines = append(lines, s.name+": "+strconv.Itoa(r.Status)+" "+strings.TrimSpace(string(r.Body)))
	}
	data, _ := os.ReadFile(calls)
	lines = append(lines, "calls: "+strings.ReplaceAll(strings.TrimSpace(string(data)), "\n", " | "))
	goldenCompare(t, "simulators_b60.golden", lines)
}
