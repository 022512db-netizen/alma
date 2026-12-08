//go:build windows

package app

import (
	"bytes"
	"image"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
	"unsafe"
)

// TestSlpLive puts the privacy screen up over the real desktop, in a
// signed-in session (ALMA_SLW_LIVE, as TestSlwLive), and proves what the
// phone gets through it:
//   - the control: the same windows without the capture exclusion are
//     found by the probe, and the phone's picture goes black;
//   - with it: the probe finds nothing, the picture is the desktop, as
//     before the curtain;
//   - the phone's clicks land on the window under it, which keeps its
//     place in the phone's window list while the curtain isn't in it;
//   - Esc from the phone (injected) doesn't lift it, a held one at the
//     computer does.
//
// The curtain is always taken down at the end.
func TestSlpLive(t *testing.T) {
	dir := os.Getenv("ALMA_SLW_LIVE")
	if dir == "" {
		t.Skip("ALMA_SLW_LIVE not set")
	}
	if err := slwCheckDesktop(); err != nil {
		t.Fatalf("desktop: %v", err)
	}
	slwUser32.NewProc("SetProcessDpiAwarenessContext").Call(^uintptr(0) - 3)
	tag := strconv.Itoa(os.Getpid())
	text := slpText{Line: "Alma 远程控制中", Hint: "按住 Esc 显示屏幕"}

	// Something to click under the curtain, from another process.
	log := filepath.Join(dir, "curtain-"+tag+".log")
	_ = os.Remove(log)
	ps := filepath.Join(dir, "curtain-target-"+tag+".ps1")
	if err := os.WriteFile(ps, []byte(slwInputTargetPS), 0o644); err != nil {
		t.Fatal(err)
	}
	title := "Alma curtain target " + tag
	cmd := exec.Command("powershell", "-NoProfile", "-ExecutionPolicy", "Bypass", "-STA", "-File", ps, title, log, "260", "200")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _, _ = cmd.Process.Wait() }()
	var target int64
	for deadline := time.Now().Add(20 * time.Second); target == 0 && time.Now().Before(deadline); time.Sleep(200 * time.Millisecond) {
		rows, _ := slwWindows(slwWindowsRequest{})
		for _, r := range rows {
			if r.Title == title {
				target = r.ID
			}
		}
	}
	if target == 0 {
		t.Fatalf("%q never listed", title)
	}
	if err := slwFocusWindow(target); err != nil {
		t.Fatalf("focus: %v", err)
	}
	time.Sleep(500 * time.Millisecond)

	shot := func(name string) image.Image {
		t.Helper()
		jpg, w, h, err := slwShot(slwShotRequest{MaxWidth: 1280, Quality: 0.7})
		if err != nil {
			t.Fatalf("%s: shot: %v", name, err)
		}
		_ = os.WriteFile(filepath.Join(dir, "curtain-"+name+".jpg"), jpg, 0o644)
		img, err := jpeg.Decode(bytes.NewReader(jpg))
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%s: %d×%d, %.1f%% black", name, w, h, 100*slpBlackShare(img))
		return img
	}
	before := shot("before")
	if slpBlackShare(before) > 0.9 {
		t.Fatalf("the desktop is black before any curtain: nothing to tell apart")
	}

	// The control: no exclusion, so the probe sees it and so would the phone.
	ctl, err := slpShowWith(text, nil, slpWDANone)
	if err != nil {
		t.Fatalf("control: %v", err)
	}
	time.Sleep(400 * time.Millisecond)
	ctlShot := shot("control")
	ctl.Close()
	if !ctl.seen {
		t.Errorf("control: the probe didn't find the pattern of a curtain the capture sees")
	}
	if slpBlackShare(ctlShot) < 0.95 {
		t.Errorf("control: a curtain the capture sees should make the picture black")
	}

	// The privacy screen.
	lifted := make(chan struct{}, 1)
	c, err := slpShowWith(text, func() { lifted <- struct{}{} }, slpWDAExcludeCap)
	if err != nil {
		t.Fatalf("privacy screen: %v", err)
	}
	defer c.Close()
	time.Sleep(400 * time.Millisecond)
	if c.seen {
		t.Errorf("the probe found the curtain")
	}
	for _, h := range c.hwnds {
		var key uint32
		var alpha byte
		var flags uint32
		slwUser32.NewProc("GetLayeredWindowAttributes").Call(h, uintptr(unsafe.Pointer(&key)), uintptr(unsafe.Pointer(&alpha)), uintptr(unsafe.Pointer(&flags)))
		var aff uint32
		slwUser32.NewProc("GetWindowDisplayAffinity").Call(h, uintptr(unsafe.Pointer(&aff)))
		if slwCall(slwIsWindowVisible, h) == 0 || alpha != 255 || aff != slpWDAExcludeCap {
			t.Errorf("curtain %#x: visible %d, alpha %d, affinity %#x", h, slwCall(slwIsWindowVisible, h), alpha, aff)
		}
	}
	if seen, err := slpProbeSeen(c.rects); err != nil || seen {
		t.Errorf("the capture's blit finds the curtain: %v %v", seen, err)
	}
	during := shot("during")
	if b := slpBlackShare(during); b > 0.9 {
		t.Errorf("the phone's picture is black under the curtain (%.0f%%)", 100*b)
	}
	if d := slpMeanDiff(before, during); d > 12 {
		t.Errorf("the phone's picture under the curtain isn't the desktop: mean difference %.1f", d)
	}
	t.Logf("before vs during: mean difference %.1f", slpMeanDiff(before, during))

	// Not in the phone's window list; the window under it still is.
	rows, err := slwWindows(slwWindowsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	listed := false
	for _, r := range rows {
		for _, h := range c.hwnds {
			if r.ID == int64(h) {
				t.Errorf("the curtain is in the window list: %+v", r)
			}
		}
		listed = listed || r.ID == target
	}
	if !listed {
		t.Errorf("the window under the curtain left the list")
	}

	// The phone's click goes through to the window under it.
	if f, ok := slwFrame(uintptr(target)); ok {
		x, y := slwFrac(f.Left, f.Right-f.Left, 0.5), slwFrac(f.Top, f.Bottom-f.Top, 0.25)
		at := slwCall(slwWindowFromPoint, uintptr(uint32(x))|uintptr(uint32(y))<<32)
		if root := slwCall(slwGetAncestor, at, slwGARoot); root != uintptr(target) {
			t.Errorf("WindowFromPoint under the curtain: %#x (%s), want the target %#x", root, slwWindowClass(root), target)
		}
	}
	id := target
	if err := slwInput(slwInputArgs{Kind: "pointer", Action: "click", Button: "left", X: 0.5, Y: 0.25, WindowID: &id}); err != nil {
		t.Fatalf("click: %v", err)
	}
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if b, _ := os.ReadFile(log); strings.Contains(string(b), "down Left 1") {
			break
		}
	}
	if b, _ := os.ReadFile(log); !strings.Contains(string(b), "down Left 1") {
		t.Errorf("the click under the curtain didn't reach the window: log %q", b)
	} else {
		t.Logf("click went through the curtain to the window under it")
	}
	if fg := slwCall(slwGetForegroundWindow); slpIsCurtain(c, fg) {
		t.Errorf("the curtain took the foreground")
	}

	// The phone's Esc (SendInput: injected) doesn't lift it.
	if err := slwSendKeys([]slwKeyInput{{VK: slwVKEscape}}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(slpEscHold + 400*time.Millisecond)
	_ = slwSendKeys([]slwKeyInput{{VK: slwVKEscape, Flags: slwKeyUp}})
	select {
	case <-lifted:
		t.Fatalf("an injected Esc lifted the curtain")
	default:
	}
	// A physical one held at the computer does (what the hook records).
	slpEscDown = time.Now().Add(-slpEscHold)
	select {
	case <-lifted:
		t.Logf("held Esc lifted it")
	case <-time.After(2 * time.Second):
		t.Errorf("a held Esc didn't lift the curtain")
	}
	select {
	case <-c.done:
	case <-time.After(2 * time.Second):
		t.Errorf("the curtain's windows outlived the lift")
	}
	for _, h := range c.hwnds {
		if slwCall(slwIsWindow, h) != 0 {
			t.Errorf("curtain window %#x still there", h)
		}
	}
	after := shot("after")
	_ = after
}

func slpIsCurtain(c *slpWin, h uintptr) bool {
	for _, w := range c.hwnds {
		if w == h {
			return true
		}
	}
	return false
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
