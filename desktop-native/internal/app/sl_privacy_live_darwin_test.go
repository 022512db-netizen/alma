//go:build darwin && slplive

package app

// TestSlpLive puts the privacy screen up over a real Mac's desktop (a
// signed-in session whose Terminal has Screen Recording, Accessibility and
// Input Monitoring; ALMA_SLP_LIVE is a folder for its pictures and
// ALMA_SLP_HELPER the computer-use helper's binary) and proves what the
// phone gets through it:
//   - the control: the same panels without the capture exclusion are found
//     by the probe, and the app's display stream goes black, while the
//     helper's shot_display, which leaves them out by their title, does not;
//   - with it: the probe finds nothing; a display stream that was already
//     running and the helper's shots are the desktop, as before the curtain;
//   - the phone's clicks land on the window under it (another process), and
//     the curtain is never key, main or frontmost, nor in the window list;
//   - Esc from the phone (marked as the helper marks it) doesn't lift it, a
//     held one at the computer does, and its windows are gone.
//
//	go test -c -tags slplive -o slp.test ./internal/app
//	ALMA_SLP_LIVE=/tmp/slp ALMA_SLP_HELPER=AlmaComputerUse ./slp.test -test.run TestSlpLive -test.v

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

func TestMain(m *testing.M) {
	code := 1
	mygo.App.WhenReady(func() {
		go func() {
			code = m.Run()
			mygo.App.Quit()
		}()
	})
	if err := mygo.App.Run(); err != nil {
		fmt.Println(err)
	}
	os.Exit(code)
}

// slpTargetSwift is a window in another process to click through the
// curtain: it logs its frame (CG coordinates), each mouse-down, and keeps
// a small square changing so the display stream keeps sending pictures.
const slpTargetSwift = `
import AppKit
let log = CommandLine.arguments[1]
func say(_ s: String) {
	if let h = FileHandle(forWritingAtPath: log) { h.seekToEndOfFile(); h.write((s + "\n").data(using: .utf8)!); h.closeFile() }
}
final class V: NSView {
	var n = 0
	override func draw(_ r: NSRect) {
		NSColor(srgbRed: 0.85, green: 0.88, blue: 0.92, alpha: 1).setFill(); bounds.fill()
		NSColor(srgbRed: CGFloat(n % 10) / 10, green: 0.4, blue: 0.6, alpha: 1).setFill()
		NSRect(x: 20, y: 20, width: 24, height: 24).fill()
	}
	override func mouseDown(with e: NSEvent) { say("down") }
	override var acceptsFirstResponder: Bool { true }
	override func acceptsFirstMouse(for e: NSEvent?) -> Bool { true }
}
let app = NSApplication.shared
app.setActivationPolicy(.regular)
let scr = NSScreen.screens[0].frame
let w = NSWindow(contentRect: NSRect(x: scr.midX - 300, y: scr.midY - 200, width: 600, height: 400), styleMask: [.titled], backing: .buffered, defer: false)
w.title = "Alma curtain target"
let v = V(frame: w.contentView!.bounds)
w.contentView = v
w.makeKeyAndOrderFront(nil)
app.activate(ignoringOtherApps: true)
Timer.scheduledTimer(withTimeInterval: 0.1, repeats: true) { _ in v.n += 1; v.needsDisplay = true }
DispatchQueue.main.asyncAfter(deadline: .now() + 0.5) {
	let f = v.convert(v.bounds, to: nil)
	let s = w.convertToScreen(f)
	// CG coordinates: y down from the top of the main screen.
	say(String(format: "ready %.0f %.0f %.0f %.0f", s.minX, scr.maxY - s.maxY, s.width, s.height))
}
app.run()
`

type slpLiveFrame struct {
	img *image.RGBA
	at  time.Time
}

func slpRGBA(px []byte, w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i+3 < len(px) && i < w*h*4; i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = px[i+2], px[i+1], px[i], 255
	}
	return img
}

// slpHelper is the computer-use helper's daemon, for shot_display.
type slpHelper struct {
	cmd  *exec.Cmd
	conn net.Conn
	rd   *bufio.Reader
	n    int
}

func slpStartHelper(t *testing.T, bin, dir string) *slpHelper {
	sock := filepath.Join(dir, "cu.sock")
	_ = os.Remove(sock)
	cmd := exec.Command(bin, "daemon", "--socket", sock, "--idle-seconds", "300")
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("helper: %v", err)
	}
	h := &slpHelper{cmd: cmd}
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(200 * time.Millisecond) {
		if c, err := net.Dial("unix", sock); err == nil {
			h.conn, h.rd = c, bufio.NewReader(c)
			return h
		}
	}
	_ = cmd.Process.Kill()
	t.Fatal("the helper never listened")
	return nil
}

func (h *slpHelper) stop() {
	if h.conn != nil {
		_ = h.conn.Close()
	}
	_ = h.cmd.Process.Kill()
	_, _ = h.cmd.Process.Wait()
}

// shot is shot_display of the main display, as screen-live asks for it.
func (h *slpHelper) shot(t *testing.T, display uint32) image.Image {
	t.Helper()
	h.n++
	req, _ := json.Marshal(map[string]any{"id": fmt.Sprint(h.n), "cmd": "shot_display",
		"args": map[string]any{"out": "/dev/null", "max_width": 960, "display_id": display, "shows_cursor": false, "inline": true}})
	_ = h.conn.SetDeadline(time.Now().Add(20 * time.Second))
	if _, err := h.conn.Write(append(req, '\n')); err != nil {
		t.Fatalf("helper: %v", err)
	}
	line, err := h.rd.ReadBytes('\n')
	if err != nil {
		t.Fatalf("helper: %v", err)
	}
	var res struct {
		OK   bool `json:"ok"`
		Data struct {
			Data string `json:"data"`
		} `json:"data"`
		Error *struct{ Message string } `json:"error"`
	}
	if err := json.Unmarshal(line, &res); err != nil || !res.OK {
		t.Fatalf("helper shot: %v %s", err, line)
	}
	b, _ := base64.StdEncoding.DecodeString(res.Data.Data)
	img, err := jpeg.Decode(strings.NewReader(string(b)))
	if err != nil {
		t.Fatalf("helper shot: %v", err)
	}
	return img
}

var slpCG struct {
	once     sync.Once
	mouse    func(src uintptr, typ uint32, x, y float64, button uint32) uintptr
	key      func(src uintptr, code uint16, down bool) uintptr
	setField func(ev uintptr, field uint32, v int64)
	post     func(tap uint32, ev uintptr)
	release  func(p uintptr)
}

func slpLoadCG(t *testing.T) {
	slpCG.once.Do(func() {
		cg, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			t.Fatal(err)
		}
		cf, _ := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		purego.RegisterLibFunc(&slpCG.mouse, cg, "CGEventCreateMouseEvent")
		purego.RegisterLibFunc(&slpCG.key, cg, "CGEventCreateKeyboardEvent")
		purego.RegisterLibFunc(&slpCG.setField, cg, "CGEventSetIntegerValueField")
		purego.RegisterLibFunc(&slpCG.post, cg, "CGEventPost")
		purego.RegisterLibFunc(&slpCG.release, cf, "CFRelease")
	})
}

// slpPost posts an event at the HID tap; phone: marked as the helper
// marks the phone's input.
func slpPost(ev uintptr, phone bool) {
	if phone {
		slpCG.setField(ev, slpFieldUserData, slpSyntheticSentinel)
	}
	slpCG.post(0, ev) // kCGHIDEventTap
	slpCG.release(ev)
}

func slpClick(x, y float64) {
	const down, up, left = 1, 2, 0
	slpPost(slpCG.mouse(0, 5, x, y, left), true) // moved
	time.Sleep(50 * time.Millisecond)
	slpPost(slpCG.mouse(0, down, x, y, left), true)
	time.Sleep(50 * time.Millisecond)
	slpPost(slpCG.mouse(0, up, x, y, left), true)
}

func slpEsc(down, phone bool) { slpPost(slpCG.key(0, slpEscKeycode, down), phone) }

// slpOnScreenTitled: windows of this app on screen with the curtain's title.
func slpOnScreenTitled() int {
	n := 0
	mygo.RunOnMain(func() {
		sel := objc.RegisterName
		app := objc.ID(objc.GetClass("NSApplication")).Send(sel("sharedApplication"))
		for _, w := range slArrayIDs(app.Send(sel("windows"))) {
			if objc.Send[bool](w, sel("isVisible")) && slpGoString(w.Send(sel("title"))) == slpTitle {
				n++
			}
		}
	})
	return n
}

func slpGoString(id objc.ID) string {
	if id == 0 {
		return ""
	}
	p := objc.Send[*byte](id, objc.RegisterName("UTF8String"))
	if p == nil {
		return ""
	}
	n := 0
	for *(*byte)(unsafe.Add(unsafe.Pointer(p), n)) != 0 {
		n++
	}
	return string(unsafe.Slice(p, n))
}

// slpFocus: is any curtain panel key or main, or this process frontmost?
func slpFocus(c *slpMac) (key, main bool, frontPID int) {
	mygo.RunOnMain(func() {
		sel := objc.RegisterName
		c.mu.Lock()
		for _, p := range c.panels {
			key = key || objc.Send[bool](p.win, sel("isKeyWindow"))
			main = main || objc.Send[bool](p.win, sel("isMainWindow"))
		}
		c.mu.Unlock()
		ws := objc.ID(objc.GetClass("NSWorkspace")).Send(sel("sharedWorkspace"))
		if fa := ws.Send(sel("frontmostApplication")); fa != 0 {
			frontPID = objc.Send[int](fa, sel("processIdentifier"))
		}
	})
	return
}

func TestSlpLive(t *testing.T) {
	dir := os.Getenv("ALMA_SLP_LIVE")
	if dir == "" {
		t.Skip("ALMA_SLP_LIVE not set")
	}
	_ = os.MkdirAll(dir, 0o755)
	if err := slpLoad(); err != nil {
		t.Fatal(err)
	}
	slpLoadCG(t)
	if slpLocked() {
		t.Fatal("the Mac is locked")
	}
	text := slpText{Line: "In use remotely with Alma", Hint: "Hold Esc to show the screen"}
	save := func(name string, img image.Image) {
		f, err := os.Create(filepath.Join(dir, "curtain-"+name+".png"))
		if err == nil {
			_ = png.Encode(f, img)
			_ = f.Close()
		}
	}

	// The window to click, from another process.
	log := filepath.Join(dir, "target.log")
	_ = os.WriteFile(log, nil, 0o644)
	src := filepath.Join(dir, "target.swift")
	bin := filepath.Join(dir, "curtain-target")
	if err := os.WriteFile(src, []byte(slpTargetSwift), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("swiftc", "-O", "-o", bin, src).CombinedOutput(); err != nil {
		t.Fatalf("swiftc: %v\n%s", err, out)
	}
	target := exec.Command(bin, log)
	if err := target.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = target.Process.Kill(); _, _ = target.Process.Wait() }()
	var tx, ty, tw, th float64
	for deadline := time.Now().Add(20 * time.Second); tw == 0 && time.Now().Before(deadline); time.Sleep(200 * time.Millisecond) {
		b, _ := os.ReadFile(log)
		for _, l := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(l, "ready ") {
				_, _ = fmt.Sscanf(l, "ready %f %f %f %f", &tx, &ty, &tw, &th)
			}
		}
	}
	if tw == 0 {
		t.Fatal("the target window never came up")
	}
	downs := func() int {
		b, _ := os.ReadFile(log)
		return strings.Count(string(b), "down\n")
	}

	var display uint32
	mygo.RunOnMain(func() {
		if s := slpScreens(); len(s) > 0 {
			display = s[0].display
		}
	})
	t.Logf("display %d, target at %.0f,%.0f %.0f×%.0f, pid %d", display, tx, ty, tw, th, target.Process.Pid)

	// The app's display stream, running before the curtain comes.
	var fmu sync.Mutex
	var last slpLiveFrame
	capt, err := herdr.SlStartCapture(herdr.SlCaptureOptions{DisplayID: display, MaxW: 960, MaxH: 600, FPS: 15, HideCursor: true, Full: true,
		Video: func(f herdr.Z4NativeFrame) {
			px, w, h := herdr.SlFramePixels(f)
			if px == nil {
				return
			}
			img := slpRGBA(px, w, h)
			fmu.Lock()
			last = slpLiveFrame{img, time.Now()}
			fmu.Unlock()
		}})
	if err != nil {
		t.Fatalf("display stream: %v", err)
	}
	defer capt.Stop()
	frameAfter := func(name string, at time.Time) image.Image {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
			fmu.Lock()
			f := last
			fmu.Unlock()
			if f.img != nil && f.at.After(at) {
				save(name, f.img)
				t.Logf("%s: %.1f%% black", name, 100*slpBlackShare(f.img))
				return f.img
			}
		}
		t.Fatalf("%s: no picture from the display stream", name)
		return nil
	}

	var helper *slpHelper
	if hb := os.Getenv("ALMA_SLP_HELPER"); hb != "" {
		helper = slpStartHelper(t, hb, dir)
		defer helper.stop()
	} else {
		t.Log("ALMA_SLP_HELPER not set: shot_display not checked")
	}
	helperShot := func(name string) image.Image {
		img := helper.shot(t, display)
		save(name, img)
		t.Logf("%s: %d×%d, %.1f%% black", name, img.Bounds().Dx(), img.Bounds().Dy(), 100*slpBlackShare(img))
		return img
	}

	time.Sleep(time.Second)
	before := frameAfter("before", time.Now())
	if slpBlackShare(before) > 0.9 {
		t.Fatal("the desktop is black before the curtain: nothing to compare with")
	}
	var hBefore image.Image
	if helper != nil {
		hBefore = helperShot("helper-before")
	}

	// The control: no exclusion. The probe must see the pattern, and the
	// curtain must come out black in the app's stream.
	ctl, err := slpShowWith(text, nil, false)
	if err != nil {
		t.Fatalf("control: %v", err)
	}
	if !ctl.seen {
		ctl.Close()
		t.Fatal("control: the probe didn't find the pattern on panels the capture does see; the proof would prove nothing")
	}
	time.Sleep(slpFadeIn + 150*time.Millisecond)
	ctlShot := frameAfter("control", time.Now())
	var hCtl image.Image
	if helper != nil {
		hCtl = helperShot("helper-control")
	}
	ctl.Close()
	if b := slpBlackShare(ctlShot); b < 0.95 {
		t.Fatalf("control: the stream isn't black under a curtain it can see (%.1f%%)", 100*b)
	}
	if hCtl != nil && slpBlackShare(hCtl) > 0.9 {
		t.Fatalf("control: the helper's shot is black (%.1f%%): it doesn't leave the curtain out", 100*slpBlackShare(hCtl))
	}
	time.Sleep(400 * time.Millisecond)

	// The real one.
	dismissed := make(chan struct{}, 1)
	c, err := slpShowWith(text, func() { dismissed <- struct{}{} }, true)
	if err != nil {
		t.Fatalf("privacy screen: %v", err)
	}
	defer c.Close()
	if c.seen {
		t.Fatal("the probe saw the pattern through the exclusion")
	}
	ids := c.Windows()
	t.Logf("curtain up: windows %v, tap %v", ids, c.tap.port != 0)
	if c.tap.port == 0 {
		t.Fatal("no event tap (Input Monitoring / Accessibility): the Esc hold can't tell the phone's keys apart")
	}
	time.Sleep(slpFadeIn + 150*time.Millisecond)
	if n := slpOnScreenTitled(); n != len(ids) || n == 0 {
		t.Fatalf("%d curtain windows on screen, want %d", n, len(ids))
	}
	during := frameAfter("during", time.Now())
	if b := slpBlackShare(during); b > 0.9 {
		t.Fatalf("the running stream is black under the curtain (%.1f%%)", 100*b)
	}
	if d := slpMeanDiff(before, during); d > 12 {
		t.Fatalf("the running stream differs from the desktop by %.1f under the curtain", d)
	}
	t.Logf("stream before vs during: mean difference %.1f", slpMeanDiff(before, during))
	if helper != nil {
		hDuring := helperShot("helper-during")
		if b := slpBlackShare(hDuring); b > 0.9 {
			t.Fatalf("the helper's shot is black under the curtain (%.1f%%)", 100*b)
		}
		if d := slpMeanDiff(hBefore, hDuring); d > 12 {
			t.Fatalf("the helper's shot differs from the desktop by %.1f under the curtain", d)
		}
		t.Logf("helper before vs during: mean difference %.1f", slpMeanDiff(hBefore, hDuring))
	}
	// A new stream (a phone that connects now) leaves it out too.
	if px, err := herdr.SlProbeDisplay(display, 0, 0, 1e4, 1e4, 480, 300); err == nil {
		img := slpRGBA(px, 480, 300)
		save("new-stream", img)
		if b := slpBlackShare(img); b > 0.9 {
			t.Fatalf("a new stream is black under the curtain (%.1f%%)", 100*b)
		}
	}

	// Not in the phone's window list.
	srcs, err := herdr.SlListSources(false, true)
	if err != nil {
		t.Fatalf("window list: %v", err)
	}
	for _, s := range srcs {
		for _, id := range ids {
			if s.ID == fmt.Sprintf("window:%d:0", id) {
				t.Fatalf("the curtain %d is in the window list", id)
			}
		}
	}

	// The phone's click reaches the window under it.
	n0 := downs()
	slpClick(tx+tw/2, ty+th/2)
	for deadline := time.Now().Add(3 * time.Second); downs() == n0 && time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
	}
	if downs() == n0 {
		t.Fatal("the click didn't reach the window under the curtain")
	}
	time.Sleep(300 * time.Millisecond)
	key, main, front := slpFocus(c)
	t.Logf("after the click: curtain key %v, main %v; frontmost pid %d (target %d, this %d)", key, main, front, target.Process.Pid, os.Getpid())
	if key || main {
		t.Fatal("the curtain became key or main")
	}
	if front == os.Getpid() {
		t.Fatal("the curtain's app came to the front")
	}

	// The phone's Esc, held, doesn't lift it.
	slpEsc(true, true)
	time.Sleep(slpEscHold + 500*time.Millisecond)
	slpEsc(false, true)
	select {
	case <-dismissed:
		t.Fatal("the phone's Esc lifted the curtain")
	default:
	}
	if len(c.Windows()) == 0 {
		t.Fatal("the curtain went away on the phone's Esc")
	}

	// Esc held at the computer does.
	slpEsc(true, false)
	select {
	case <-dismissed:
		t.Fatal("lifted before the hold")
	case <-time.After(slpEscHold - 400*time.Millisecond):
	}
	select {
	case <-dismissed:
	case <-time.After(2 * time.Second):
		slpEsc(false, false)
		t.Fatal("holding Esc didn't lift the curtain")
	}
	slpEsc(false, false)
	time.Sleep(300 * time.Millisecond)
	if n := slpOnScreenTitled(); n != 0 {
		t.Fatalf("%d curtain windows still on screen after the lift", n)
	}
	if key, main, _ := slpFocus(c); key || main {
		t.Fatal("the curtain was key or main")
	}
	after := frameAfter("after", time.Now())
	if d := slpMeanDiff(before, after); d > 12 {
		t.Fatalf("the desktop after the lift differs by %.1f", d)
	}
}

// slpBlackShare is the share of (near) black pixels, on a sparse grid.
func slpBlackShare(img image.Image) float64 {
	b := img.Bounds()
	n, black := 0, 0
	for y := b.Min.Y; y < b.Max.Y; y += 4 {
		for x := b.Min.X; x < b.Max.X; x += 4 {
			r, g, bl, _ := img.At(x, y).RGBA()
			n++
			if r>>8 < 24 && g>>8 < 24 && bl>>8 < 24 {
				black++
			}
		}
	}
	return float64(black) / float64(max(n, 1))
}

// slpMeanDiff is the mean per-channel difference of two pictures, 0…255.
func slpMeanDiff(a, b image.Image) float64 {
	ab, bb := a.Bounds(), b.Bounds()
	if ab != bb {
		return 255
	}
	var sum, n float64
	for y := ab.Min.Y; y < ab.Max.Y; y += 4 {
		for x := ab.Min.X; x < ab.Max.X; x += 4 {
			r1, g1, b1, _ := a.At(x, y).RGBA()
			r2, g2, b2, _ := b.At(x, y).RGBA()
			for _, d := range []int{int(r1>>8) - int(r2>>8), int(g1>>8) - int(g2>>8), int(b1>>8) - int(b2>>8)} {
				sum += float64(max(d, -d))
				n++
			}
		}
	}
	return sum / max(n, 1)
}
