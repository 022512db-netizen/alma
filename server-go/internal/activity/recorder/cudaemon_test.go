//go:build !windows

package recorder

import (
	"bufio"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// buildFakeCU builds contract/fakecu, the daemon stand-in.
func buildFakeCU(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "fakecu")
	out, err := exec.Command("go", "build", "-o", bin, "github.com/yetone/alma/server-go/contract/fakecu").CombinedOutput()
	if err != nil {
		t.Fatalf("build fakecu: %v\n%s", err, out)
	}
	return bin
}

func writeFrame(t *testing.T, path string, shade uint8) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 320, 180))
	for y := 0; y < 180; y++ {
		for x := 0; x < 320; x++ {
			img.Set(x, y, color.RGBA{shade, shade, shade, 255})
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := jpeg.Encode(f, img, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatal(err)
	}
}

func fakeLog(t *testing.T, dir string) []string {
	t.Helper()
	b, _ := os.ReadFile(filepath.Join(dir, "log"))
	var out []string
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if l != "" {
			f := strings.Fields(l)
			out = append(out, strings.Join(f[:len(f)-1], " "))
		}
	}
	return out
}

func TestCUSocketPath(t *testing.T) {
	if got := CUSocketPath("/u", ""); got != "/u/computer-use.sock" {
		t.Fatal(got)
	}
	// Node: createHash('sha1').update('/x/AlmaComputerUse').digest('hex').slice(0, 8)
	if got := CUSocketPath("/u", "/x/AlmaComputerUse"); got != "/u/computer-use-2ccb79ca.sock" {
		t.Fatal(got)
	}
}

func TestCUDaemonSpawnShotAndReuse(t *testing.T) {
	bin := buildFakeCU(t)
	frames := t.TempDir()
	t.Setenv("ALMA_TEST_FAKECU_FRAMES", frames)
	writeFrame(t, filepath.Join(frames, "current.jpg"), 90)
	// A short folder: unix socket paths are limited to ~104 bytes.
	ud, err := os.MkdirTemp("/tmp", "cu")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(ud)
	var logs []string
	var mu sync.Mutex
	d := &CUDaemon{Helper: func() string { return bin }, UserData: filepath.Join(ud, "data"), Logf: func(f string, a ...any) {
		mu.Lock()
		logs = append(logs, f)
		mu.Unlock()
	}, Grants: func() (bool, bool) { return true, true }}
	out := filepath.Join(ud, "a.jpg")
	p, err := d.ShotDisplay(out, 160, 0.4)
	if err != nil || p != out {
		t.Fatalf("shot: %q %v", p, err)
	}
	if _, err := os.Stat(out); err != nil {
		t.Fatal(err)
	}
	if !d.Started() {
		t.Fatal("daemon not spawned")
	}
	if _, err := d.ShotDisplay(filepath.Join(ud, "b.jpg"), 160, 0.4); err != nil {
		t.Fatal(err)
	}
	// One daemon, one connection, both shots on it; no permissions probe for
	// a daemon Go started.
	if got := strings.Join(fakeLog(t, frames), ","); got != "start,conn,cmd shot_display,cmd shot_display" {
		t.Fatal(got)
	}
	// A second client (Node, waking) adopts the same daemon: the grants
	// match, so it is kept.
	d2 := &CUDaemon{Helper: func() string { return bin }, UserData: filepath.Join(ud, "data"), Grants: func() (bool, bool) { return true, true }}
	if _, err := d2.ShotDisplay(filepath.Join(ud, "c.jpg"), 160, 0.4); err != nil {
		t.Fatal(err)
	}
	if d2.Started() {
		t.Fatal("second client spawned a second daemon")
	}
	if got := strings.Count(strings.Join(fakeLog(t, frames), ","), "start"); got != 1 {
		t.Fatalf("daemons started: %d", got)
	}
	d2.Close()
	d.Close()
	deadline := time.Now().Add(3 * time.Second)
	for d.Started() && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if d.Started() {
		t.Fatal("daemon still running after Close")
	}
	if _, err := d.ShotDisplay(filepath.Join(ud, "d.jpg"), 160, 0.4); err == nil || err.Error() != "Alma is quitting." {
		t.Fatalf("after Close: %v", err)
	}
}

func TestCUDaemonMissingFrameAndHelper(t *testing.T) {
	d := &CUDaemon{Helper: func() string { return "" }, UserData: t.TempDir()}
	if d.Available() {
		t.Fatal("available without a helper")
	}
	if _, err := d.ShotDisplay("/x.jpg", 10, 10); err == nil || !strings.Contains(err.Error(), "helper not found") {
		t.Fatal(err)
	}
}

// A daemon this process did not start that lacks a grant the app holds is
// asked to shut down and replaced (adoptOrReplace).
func TestCUDaemonReplacesForeignWithoutGrants(t *testing.T) {
	ud, err := os.MkdirTemp("/tmp", "cu")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(ud)
	bin := buildFakeCU(t)
	sock := CUSocketPath(ud, bin)
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	var cmds []string
	var mu sync.Mutex
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				sc := bufio.NewScanner(c)
				for sc.Scan() {
					var req struct {
						ID  string `json:"id"`
						Cmd string `json:"cmd"`
					}
					_ = json.Unmarshal(sc.Bytes(), &req)
					mu.Lock()
					cmds = append(cmds, req.Cmd)
					mu.Unlock()
					switch req.Cmd {
					case "permissions":
						c.Write([]byte(`{"id":"` + req.ID + `","ok":true,"data":{"accessibility":true,"screen_recording":false}}` + "\n"))
					case "shutdown":
						c.Write([]byte(`{"id":"` + req.ID + `","ok":true,"data":{}}` + "\n"))
						ln.Close()
						os.Remove(sock)
						return
					}
				}
			}(c)
		}
	}()
	frames := t.TempDir()
	t.Setenv("ALMA_TEST_FAKECU_FRAMES", frames)
	writeFrame(t, filepath.Join(frames, "current.jpg"), 200)
	var logs []string
	d := &CUDaemon{Helper: func() string { return bin }, UserData: ud, Grants: func() (bool, bool) { return true, false }, Logf: func(f string, a ...any) {
		mu.Lock()
		logs = append(logs, f)
		mu.Unlock()
	}}
	defer d.Close()
	if _, err := d.ShotDisplay(filepath.Join(ud, "a.jpg"), 160, 0.4); err != nil {
		t.Fatal(err)
	}
	if !d.Started() {
		t.Fatal("no daemon of our own")
	}
	mu.Lock()
	defer mu.Unlock()
	if strings.Join(cmds, ",") != "permissions,shutdown" {
		t.Fatal(cmds)
	}
	if len(logs) == 0 || !strings.Contains(logs[0], "replacing a daemon") {
		t.Fatal(logs)
	}
}
