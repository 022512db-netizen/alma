//go:build z3real && linux

package app

// Drags from another application onto the native surface on X11
// (surface_drop_xds.go in mygo): XdndDirectSave sources (an archive's
// entries, Chrome's image) drop files written into a temporary folder,
// and a browser's link is no file drag. The source is a GTK 3 window of
// testdata/z3_xds_source.py; xdotool drags (XTEST).
//
//	xvfb-run -a -s '-screen 0 1600x900x24' env GDK_BACKEND=x11 \
//	  go test -tags z3real -count=1 -run Z3Drop -v ./internal/app
//
// On a Plasma Wayland session Z3_DRAG=ydotool drags with ydotool (uinput,
// YDOTOOL_SOCKET) and a KWin script places the windows; XDS is X11's, so
// only the uri-list tests apply there:
//
//	Z3_DRAG=ydotool GDK_BACKEND=wayland ./app.test -test.run 'Z3Drop(Link|File|Leave)$' -test.v

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

var (
	z3DropOnce  sync.Once
	z3DropFiles = make(chan []string, 4)
	z3DropOver  atomic.Bool
	z3DropAway  bool // z3DropFrom leaves the window before releasing
)

func z3DropWindow(t *testing.T) {
	z3DropOnce.Do(func() {
		done := make(chan struct{})
		mygo.RunOnMain(func() {
			mygo.NewWindow(mygo.WindowOptions{
				Title: "z3drop", X: 100, Y: 100, Width: 700, Height: 500,
				Content: ui.View(func(c *ui.Context) {
					e := ui.Column(c).Grow(1).FillWidth()
					if f := e.DroppedFiles(); len(f) > 0 {
						z3DropFiles <- f
					}
					if e.FileDragOver() {
						z3DropOver.Store(true)
					}
				}),
			})
			close(done)
		})
		<-done
		time.Sleep(2 * time.Second)
		if z3Wayland() {
			z3Place(t, "z3drop", 100, 100, 700, 500)
		}
	})
}

func z3Wayland() bool { return os.Getenv("Z3_DRAG") == "ydotool" }

// z3Place puts the window titled caption at x, y through a KWin script:
// a Wayland client cannot place itself.
func z3Place(t *testing.T, caption string, x, y, w, h int) {
	js := filepath.Join(t.TempDir(), "place.js")
	os.WriteFile(js, []byte(`for (const w of workspace.windowList()) if (w.caption == "`+caption+`") `+
		`w.frameGeometry = {x: `+strconv.Itoa(x)+`, y: `+strconv.Itoa(y)+`, width: `+strconv.Itoa(w)+`, height: `+strconv.Itoa(h)+`};`), 0o644)
	q := func(args ...string) string {
		out, err := exec.Command("qdbus6", append([]string{"org.kde.KWin", "/Scripting"}, args...)...).Output()
		if err != nil {
			t.Fatalf("qdbus6 %v: %v", args, err)
		}
		return strings.TrimSpace(string(out))
	}
	id := q("org.kde.kwin.Scripting.loadScript", js, "z3place")
	exec.Command("qdbus6", "org.kde.KWin", "/Scripting/Script"+id, "org.kde.kwin.Script.run").Run()
	time.Sleep(300 * time.Millisecond)
	q("org.kde.kwin.Scripting.unloadScript", "z3place")
}

var z3PointerAt [2]int

func z3Ydotool(t *testing.T, args ...string) {
	if out, err := exec.Command("ydotool", args...).CombinedOutput(); err != nil {
		t.Fatalf("ydotool %v: %v %s", args, err, out)
	}
}

// z3Pointer drives the pointer with xdotool, or with ydotool, whose
// relative moves come doubled.
func z3Pointer(t *testing.T, args ...string) {
	if !z3Wayland() {
		z3Xdotool(t, args...)
		return
	}
	switch args[0] {
	case "mousemove":
		x, _ := strconv.Atoi(args[1])
		y, _ := strconv.Atoi(args[2])
		if z3PointerAt == [2]int{} {
			z3Ydotool(t, "mousemove", "-x", "-3000", "-y", "-3000")
		} else {
			x, y = x-z3PointerAt[0], y-z3PointerAt[1]
		}
		z3Ydotool(t, "mousemove", "-x", strconv.Itoa(x/2), "-y", strconv.Itoa(y/2))
		z3PointerAt[0], z3PointerAt[1] = z3PointerAt[0]+x/2*2, z3PointerAt[1]+y/2*2
	case "mousedown":
		z3Ydotool(t, "click", "0x40")
	case "mouseup":
		z3Ydotool(t, "click", "0x80")
	}
}

func z3Xdotool(t *testing.T, args ...string) {
	if out, err := exec.Command("xdotool", args...).CombinedOutput(); err != nil {
		t.Fatalf("xdotool %v: %v %s", args, err, out)
	}
}

// z3DropFrom drags from a source of mode onto the window and returns what
// dropped there (nil after wait) and whether it was a file drag over it.
func z3DropFrom(t *testing.T, mode string, wait time.Duration, extra ...string) ([]string, bool) {
	z3DropWindow(t)
	for len(z3DropFiles) > 0 {
		<-z3DropFiles
	}
	z3DropOver.Store(false)
	cmd := exec.Command("python3", append([]string{"testdata/z3_xds_source.py", mode, "1000", "100"}, extra...)...)
	cmd.Stderr = os.Stderr
	out, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	lines := make(chan string, 16)
	go func() {
		sc := bufio.NewScanner(out)
		for sc.Scan() {
			t.Logf("source: %s", sc.Text())
			lines <- sc.Text()
		}
	}()
	select {
	case <-lines:
	case <-time.After(10 * time.Second):
		t.Fatal("source never showed")
	}
	if z3Wayland() {
		time.Sleep(time.Second) // KWin knows the new window's caption a moment after it maps
		z3Place(t, "z3-source", 1000, 100, 200, 200)
	}
	time.Sleep(500 * time.Millisecond)
	z3Pointer(t, "mousemove", "1100", "200")
	time.Sleep(200 * time.Millisecond)
	z3Pointer(t, "mousedown", "1")
	for x := 1090; x >= 400; x -= 30 {
		z3Pointer(t, "mousemove", strconv.Itoa(x), strconv.Itoa(200+(1090-x)/5))
		time.Sleep(30 * time.Millisecond)
	}
	z3Pointer(t, "mousemove", "400", "350")
	time.Sleep(time.Second)
	over := z3DropOver.Load()
	if z3DropAway {
		// Back out of the window, released over no destination.
		for x := 430; x <= 1300; x += 30 {
			z3Pointer(t, "mousemove", strconv.Itoa(x), "700")
			time.Sleep(30 * time.Millisecond)
		}
		time.Sleep(500 * time.Millisecond)
	}
	z3Pointer(t, "mouseup", "1")
	select {
	case f := <-z3DropFiles:
		return f, over
	case <-time.After(wait):
		return nil, over
	}
}

func z3DropCheck(t *testing.T, files []string, names ...string) {
	t.Helper()
	if len(files) != len(names) {
		t.Fatalf("dropped %v, want %v", files, names)
	}
	for i, f := range files {
		if filepath.Base(f) != names[i] || !strings.HasPrefix(filepath.Base(filepath.Dir(f)), "mygo-drop-") {
			t.Errorf("dropped %q, want %s in a mygo-drop- folder", f, names[i])
		}
		if b, err := os.ReadFile(f); err != nil || string(b) != "z3-xds-data" {
			t.Errorf("%s: %q %v", f, b, err)
		}
	}
	os.RemoveAll(filepath.Dir(files[0]))
}

func TestZ3DropXDSSave(t *testing.T) {
	files, over := z3DropFrom(t, "save", 10*time.Second)
	if !over {
		t.Error("no file drag over the window")
	}
	z3DropCheck(t, files, "shot.png")
}

func TestZ3DropXDSArchive(t *testing.T) {
	files, _ := z3DropFrom(t, "archive", 10*time.Second)
	z3DropCheck(t, files, "a.txt", "b.txt")
}

func TestZ3DropXDSFallback(t *testing.T) {
	files, over := z3DropFrom(t, "fallback", 10*time.Second)
	if !over {
		t.Error("no file drag over the window")
	}
	z3DropCheck(t, files, "shot.png")
}

// TestZ3DropLinkImage: Chrome's image, a link and XDS: the file.
func TestZ3DropLinkImage(t *testing.T) {
	files, over := z3DropFrom(t, "linkxds", 10*time.Second)
	if !over {
		t.Error("no file drag over the window")
	}
	z3DropCheck(t, files, "shot.png")
}

// TestZ3DropLink: a link is no file drag, as in Chromium.
func TestZ3DropLink(t *testing.T) {
	files, over := z3DropFrom(t, "link", 3*time.Second)
	if over || files != nil {
		t.Errorf("a link dragged over: file drag %v, dropped %v", over, files)
	}
}

func TestZ3DropFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "plain.txt")
	os.WriteFile(p, []byte("x"), 0o644)
	files, over := z3DropFrom(t, "file", 10*time.Second, p)
	if !over || len(files) != 1 || files[0] != p {
		t.Errorf("file drag %v, dropped %v", over, files)
	}
}

// TestZ3DropLeave: a file dragged over and out drops nothing, and the next
// drag over is told apart afresh (its uri-list was let go on leave).
func TestZ3DropLeave(t *testing.T) {
	p := filepath.Join(t.TempDir(), "plain.txt")
	os.WriteFile(p, []byte("x"), 0o644)
	z3DropAway = true
	files, over := z3DropFrom(t, "file", 3*time.Second, p)
	z3DropAway = false
	if !over || files != nil {
		t.Errorf("dragged over and out: file drag %v, dropped %v", over, files)
	}
	files, over = z3DropFrom(t, "link", 3*time.Second)
	if over || files != nil {
		t.Errorf("a link after: file drag %v, dropped %v", over, files)
	}
}
