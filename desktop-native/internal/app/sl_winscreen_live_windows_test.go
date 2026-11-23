//go:build windows

package app

import (
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// TestSlwLive grabs the primary display and moves the pointer, in a signed-in
// session (a scheduled task with /IT: ssh's session has no desktop). Set
// ALMA_SLW_LIVE to a folder for the shots.
func TestSlwLive(t *testing.T) {
	dir := os.Getenv("ALMA_SLW_LIVE")
	if dir == "" {
		t.Skip("ALMA_SLW_LIVE not set")
	}
	if err := slwCheckDesktop(); err != nil {
		t.Fatalf("desktop: %v", err)
	}
	for _, c := range []struct {
		name   string
		maxW   int
		cursor bool
	}{{"full", 0, true}, {"1280", 1280, true}, {"nocursor", 1280, false}} {
		jpg, w, h, err := slwShot(slwShotRequest{MaxWidth: c.maxW, Quality: 0.55, Cursor: c.cursor})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		t.Logf("%s: %d×%d, %d bytes", c.name, w, h, len(jpg))
		if err := os.WriteFile(filepath.Join(dir, c.name+".jpg"), jpg, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mon, err := slwMonitor(nil)
	if err != nil {
		t.Fatal(err)
	}
	getPos := slwUser32.NewProc("GetCursorPos")
	var was [2]int32
	getPos.Call(uintptr(unsafe.Pointer(&was)))
	defer func() {
		slwUser32.NewProc("SetCursorPos").Call(uintptr(was[0]), uintptr(was[1]))
	}()
	for _, f := range [][2]float64{{0.25, 0.5}, {0.5, 0.5}, {0.9, 0.1}} {
		if err := slwInput(slwInputArgs{Kind: "pointer", Action: "move", X: f[0], Y: f[1]}); err != nil {
			t.Fatalf("move: %v", err)
		}
		var at [2]int32
		getPos.Call(uintptr(unsafe.Pointer(&at)))
		wx := slwFrac(mon.Left, mon.Right-mon.Left, f[0])
		wy := slwFrac(mon.Top, mon.Bottom-mon.Top, f[1])
		if d := max(slwAbs32(at[0]-wx), slwAbs32(at[1]-wy)); d > 1 {
			t.Errorf("move %v: cursor at %v, want (%d, %d)", f, at, wx, wy)
		}
	}
	// A key nothing reacts to: SendInput takes it.
	if err := slwSendKeys([]slwKeyInput{{VK: slwVKShift}, {VK: slwVKShift, Flags: slwKeyUp}}); err != nil {
		t.Fatalf("keys: %v", err)
	}
	t.Logf("monitor %+v", mon)
}

func slwAbs32(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}

// TestSlwLiveWindows lists the windows, shoots and focuses the first one
// and moves the pointer into it, in a signed-in session like TestSlwLive.
// Set ALMA_SLW_LIVE to a folder for the shots.
func TestSlwLiveWindows(t *testing.T) {
	dir := os.Getenv("ALMA_SLW_LIVE")
	if dir == "" {
		t.Skip("ALMA_SLW_LIVE not set")
	}
	rows, err := slwWindows(slwWindowsRequest{Icons: true, ThumbWidth: 240})
	if err != nil {
		t.Fatalf("windows: %v", err)
	}
	if len(rows) == 0 {
		t.Fatal("no windows listed")
	}
	focused := 0
	for _, r := range rows {
		t.Logf("%d pid %d %q %q %d×%d at (%d, %d) on %d focused=%v icon=%dB thumb=%d×%d",
			r.ID, r.PID, r.App, r.Title, r.Width, r.Height, r.X, r.Y, r.DisplayID, r.Focused, len(r.Icon), r.ThumbWidth, r.ThumbHeight)
		if r.Focused {
			focused++
		}
		if r.Width < slwMinWindowW || r.Height < slwMinWindowH || r.App == "" || r.Title == "" {
			t.Errorf("row %d should not be listed: %+v", r.ID, r)
		}
	}
	if focused > 1 {
		t.Errorf("%d rows focused, want at most one", focused)
	}
	win := rows[0]
	for i, r := range rows {
		if r.Thumb != "" && i < 3 {
			if b, err := base64Decode(r.Thumb); err == nil {
				_ = os.WriteFile(filepath.Join(dir, "thumb"+strconv.Itoa(i)+".jpg"), b, 0o644)
			}
		}
		if r.Icon != "" && i < 3 {
			if b, err := base64Decode(r.Icon); err == nil {
				_ = os.WriteFile(filepath.Join(dir, "icon"+strconv.Itoa(i)+".png"), b, 0o644)
			}
		}
	}
	id := win.ID
	jpg, w, h, info, err := slwShotWindow(slwShotRequest{WindowID: &id, MaxWidth: 1280, Quality: 0.6, Cursor: true})
	if err != nil {
		t.Fatalf("shot window: %v", err)
	}
	t.Logf("window shot %d×%d, %d bytes, info %+v", w, h, len(jpg), info)
	if info.Title != win.Title || info.Width != win.Width {
		t.Errorf("info %+v differs from the row %+v", info, win)
	}
	if err := os.WriteFile(filepath.Join(dir, "window.jpg"), jpg, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := slwFocusWindow(id); err != nil {
		t.Fatalf("focus: %v", err)
	}
	fg, _, _ := slwGetForegroundWindow.Call()
	t.Logf("foreground after focus: %d (want %d)", fg, id)
	if !slwForegroundIs(uintptr(id)) {
		t.Errorf("foreground is %d after focusing %d", fg, id)
	}
	getPos := slwUser32.NewProc("GetCursorPos")
	var was [2]int32
	getPos.Call(uintptr(unsafe.Pointer(&was)))
	defer func() {
		slwUser32.NewProc("SetCursorPos").Call(uintptr(was[0]), uintptr(was[1]))
	}()
	frame, ok := slwFrame(uintptr(id))
	if !ok {
		t.Fatal("no frame")
	}
	if err := slwInput(slwInputArgs{Kind: "pointer", Action: "move", X: 0.5, Y: 0.5, WindowID: &id}); err != nil {
		t.Fatalf("move: %v", err)
	}
	var at [2]int32
	getPos.Call(uintptr(unsafe.Pointer(&at)))
	wx := slwFrac(frame.Left, frame.Right-frame.Left, 0.5)
	wy := slwFrac(frame.Top, frame.Bottom-frame.Top, 0.5)
	if d := max(slwAbs32(at[0]-wx), slwAbs32(at[1]-wy)); d > 1 {
		t.Errorf("move into the window: cursor at %v, want (%d, %d)", at, wx, wy)
	}
	gone := int64(0x7FFFFFF0)
	if _, _, _, _, err := slwShotWindow(slwShotRequest{WindowID: &gone}); !errors.Is(err, errSlwWindowClosed) {
		t.Errorf("shot of no window: %v, want window_closed", err)
	}
}

func base64Decode(s string) ([]byte, error) { return base64.StdEncoding.DecodeString(s) }

// TestSlwLiveWindowMinimised makes a window of its own, minimises it and
// checks the phone's rules: a minimised window is out of the list and its
// shots answer window_closed, while focusing it restores it in front.
func TestSlwLiveWindowMinimised(t *testing.T) {
	if os.Getenv("ALMA_SLW_LIVE") == "" {
		t.Skip("ALMA_SLW_LIVE not set")
	}
	title := "Alma slw live test " + strconv.Itoa(os.Getpid())
	hwnd := make(chan uintptr, 1)
	quit := make(chan struct{})
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		user32 := slwUser32
		inst, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("GetModuleHandleW").Call(0)
		cls, _ := syscall.UTF16PtrFromString("AlmaSlwLiveTest")
		name, _ := syscall.UTF16PtrFromString(title)
		type wndClassEx struct {
			Size, Style                        uint32
			WndProc                            uintptr
			ClsExtra, WndExtra                 int32
			Instance, Icon, Cursor, Background uintptr
			MenuName, ClassName                *uint16
			IconSm                             uintptr
		}
		wc := wndClassEx{WndProc: user32.NewProc("DefWindowProcW").Addr(), Instance: inst, ClassName: cls, Background: 6 /* COLOR_WINDOW+1 */}
		wc.Size = uint32(unsafe.Sizeof(wc))
		user32.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&wc)))
		const wsOverlappedWindow, wsVisible = 0x00CF0000, 0x10000000
		h, _, _ := user32.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(name)),
			wsOverlappedWindow|wsVisible, 200, 200, 640, 420, 0, 0, inst, 0)
		hwnd <- h
		if h == 0 {
			return
		}
		var msg [48]byte
		peek := user32.NewProc("PeekMessageW")
		translate, dispatch := user32.NewProc("TranslateMessage"), user32.NewProc("DispatchMessageW")
		for {
			select {
			case <-quit:
				user32.NewProc("DestroyWindow").Call(h)
				return
			default:
			}
			for {
				r, _, _ := peek.Call(uintptr(unsafe.Pointer(&msg[0])), 0, 0, 0, 1 /* PM_REMOVE */)
				if r == 0 {
					break
				}
				translate.Call(uintptr(unsafe.Pointer(&msg[0])))
				dispatch.Call(uintptr(unsafe.Pointer(&msg[0])))
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
	h := <-hwnd
	if h == 0 {
		t.Fatal("CreateWindowExW failed")
	}
	defer close(quit)
	id := int64(h)
	listed := func() bool {
		rows, err := slwWindows(slwWindowsRequest{})
		if err != nil {
			t.Fatalf("windows: %v", err)
		}
		for _, r := range rows {
			if r.ID == id {
				return true
			}
		}
		return false
	}
	time.Sleep(300 * time.Millisecond)
	if !listed() {
		t.Fatal("the new window is not listed")
	}
	if _, w, ht, info, err := slwShotWindow(slwShotRequest{WindowID: &id, Quality: 0.6}); err != nil {
		t.Fatalf("shot: %v", err)
	} else {
		t.Logf("shot %d×%d %+v", w, ht, info)
	}
	const swMinimize = 6
	slwShowWindow.Call(h, swMinimize)
	time.Sleep(300 * time.Millisecond)
	if listed() {
		t.Error("a minimised window is listed")
	}
	if _, _, _, _, err := slwShotWindow(slwShotRequest{WindowID: &id, Quality: 0.6}); !errors.Is(err, errSlwWindowClosed) {
		t.Errorf("shot of a minimised window: %v, want window_closed", err)
	}
	if err := slwInput(slwInputArgs{Kind: "pointer", Action: "move", X: 0.5, Y: 0.5, WindowID: &id}); !errors.Is(err, errSlwWindowClosed) {
		t.Errorf("input to a minimised window: %v, want window_closed", err)
	}
	if err := slwFocusWindow(id); err != nil {
		t.Fatalf("focus: %v", err)
	}
	time.Sleep(300 * time.Millisecond)
	if r, _, _ := slwIsIconic.Call(h); r != 0 {
		t.Error("focus left the window minimised")
	}
	if !slwForegroundIs(h) {
		fg, _, _ := slwGetForegroundWindow.Call()
		t.Errorf("foreground is %d after focusing %d", fg, h)
	}
	if !listed() {
		t.Error("the restored window is not listed")
	}
}
