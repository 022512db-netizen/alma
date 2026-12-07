//go:build windows

package app

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

// Windows' screen for the phone, through syscall (no cgo): GDI grabs the
// monitor (StretchBlt with HALFTONE scales it to the picture's width on the
// way), SendInput drives the pointer and the keys. The app is per-monitor
// DPI aware, so monitor rects and SendInput's coordinates are physical
// pixels.
const (
	slwSupported      = true
	slwInputSupported = true
)

var (
	slwUser32 = syscall.NewLazyDLL("user32.dll")
	slwGdi32  = syscall.NewLazyDLL("gdi32.dll")
	slwWtsapi = syscall.NewLazyDLL("wtsapi32.dll")

	slwWTSQuerySessionInformationW = slwWtsapi.NewProc("WTSQuerySessionInformationW")
	slwWTSFreeMemory               = slwWtsapi.NewProc("WTSFreeMemory")

	slwEnumDisplayMonitors     = slwUser32.NewProc("EnumDisplayMonitors")
	slwGetMonitorInfoW         = slwUser32.NewProc("GetMonitorInfoW")
	slwMonitorFromPoint        = slwUser32.NewProc("MonitorFromPoint")
	slwGetDC                   = slwUser32.NewProc("GetDC")
	slwReleaseDC               = slwUser32.NewProc("ReleaseDC")
	slwSendInput               = slwUser32.NewProc("SendInput")
	slwGetSystemMetrics        = slwUser32.NewProc("GetSystemMetrics")
	slwGetCursorInfo           = slwUser32.NewProc("GetCursorInfo")
	slwGetIconInfo             = slwUser32.NewProc("GetIconInfo")
	slwDrawIconEx              = slwUser32.NewProc("DrawIconEx")
	slwOpenInputDesktop        = slwUser32.NewProc("OpenInputDesktop")
	slwCloseDesktop            = slwUser32.NewProc("CloseDesktop")
	slwGetUserObjectInfo       = slwUser32.NewProc("GetUserObjectInformationW")
	slwCreateCompatibleDC      = slwGdi32.NewProc("CreateCompatibleDC")
	slwDeleteDC                = slwGdi32.NewProc("DeleteDC")
	slwCreateDIBSection        = slwGdi32.NewProc("CreateDIBSection")
	slwSelectObject            = slwGdi32.NewProc("SelectObject")
	slwDeleteObject            = slwGdi32.NewProc("DeleteObject")
	slwStretchBlt              = slwGdi32.NewProc("StretchBlt")
	slwSetStretchBltMode       = slwGdi32.NewProc("SetStretchBltMode")
	slwSetBrushOrgEx           = slwGdi32.NewProc("SetBrushOrgEx")
	slwGetObjectW              = slwGdi32.NewProc("GetObjectW")
	slwGdiFlush                = slwGdi32.NewProc("GdiFlush")
	slwMonitorEnumCallbackOnce sync.Once
	slwMonitorEnumCallback     uintptr
	slwMonitorMu               sync.Mutex
	slwMonitorSink             func(uintptr)
)

type slwRect struct{ Left, Top, Right, Bottom int32 }

type slwMonitorInfo struct {
	Size    uint32
	Monitor slwRect
	Work    slwRect
	Flags   uint32
}

// slwMonitor is the monitor id names (an HMONITOR, as mygo reports it),
// the primary one when it is gone; and its rect in physical pixels.
func slwMonitor(id *int64) (slwRect, error) {
	var found uintptr
	if id != nil {
		slwMonitorEnumCallbackOnce.Do(func() {
			slwMonitorEnumCallback = syscall.NewCallback(func(mon, _, _, _ uintptr) uintptr {
				if slwMonitorSink != nil {
					slwMonitorSink(mon)
				}
				return 1
			})
		})
		slwMonitorMu.Lock()
		slwMonitorSink = func(m uintptr) {
			if int64(m) == *id {
				found = m
			}
		}
		slwEnumDisplayMonitors.Call(0, 0, slwMonitorEnumCallback, 0)
		slwMonitorSink = nil
		slwMonitorMu.Unlock()
	}
	if found == 0 {
		const monitorDefaultToPrimary = 1
		found, _, _ = slwMonitorFromPoint.Call(0, monitorDefaultToPrimary)
	}
	info := slwMonitorInfo{Size: uint32(unsafe.Sizeof(slwMonitorInfo{}))}
	if r, _, err := slwGetMonitorInfoW.Call(found, uintptr(unsafe.Pointer(&info))); r == 0 {
		return slwRect{}, fmt.Errorf("no display to capture: %v", err)
	}
	return info.Monitor, nil
}

// slwCheckDesktop is errSlwLocked when the input desktop is not the user's
// Default one (Winlogon's lock screen, the secure desktop of a UAC prompt).
//
// A locked session counts too, though its input desktop is still Default:
// the lock screen's curtain (LockApp, the time and the date) is drawn there,
// so it captures, but Windows drops the input sent to it, and the password
// box behind it is on Winlogon's desktop (Discord: sukkk).
func slwCheckDesktop() error {
	if slwSessionLocked() {
		return errSlwLocked
	}
	const desktopReadObjects = 0x0001
	h, _, _ := slwOpenInputDesktop.Call(0, 0, desktopReadObjects)
	if h == 0 {
		return errSlwLocked // not ours to open: Winlogon's
	}
	defer slwCloseDesktop.Call(h)
	const uoiName = 2
	var name [64]uint16
	var n uint32
	if r, _, _ := slwGetUserObjectInfo.Call(h, uoiName, uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)*2), uintptr(unsafe.Pointer(&n))); r == 0 {
		return nil
	}
	if syscall.UTF16ToString(name[:]) != "Default" {
		return errSlwLocked
	}
	return nil
}

var (
	slwLockMu     sync.Mutex
	slwLockAt     time.Time
	slwLockCached bool
)

// slwSessionLocked: this session is behind the lock screen (WTSSessionInfoEx's
// SessionFlags), asked at most every half second, as a picture is taken
// several times a second.
func slwSessionLocked() bool {
	slwLockMu.Lock()
	defer slwLockMu.Unlock()
	if time.Since(slwLockAt) < 500*time.Millisecond {
		return slwLockCached
	}
	slwLockAt = time.Now()
	slwLockCached = slwQuerySessionLocked()
	return slwLockCached
}

func slwQuerySessionLocked() bool {
	if slwWTSQuerySessionInformationW.Find() != nil {
		return false
	}
	const (
		currentServer    = 0
		currentSession   = 0xFFFFFFFF
		wtsSessionInfoEx = 25
		sessionStateLock = 0
	)
	var buf *byte
	var n uint32
	r, _, _ := slwWTSQuerySessionInformationW.Call(currentServer, currentSession, wtsSessionInfoEx,
		uintptr(unsafe.Pointer(&buf)), uintptr(unsafe.Pointer(&n)))
	if r == 0 || buf == nil {
		return false
	}
	defer slwWTSFreeMemory.Call(uintptr(unsafe.Pointer(buf)))
	// WTSINFOEXW: DWORD Level, then the level-1 union, 8-aligned (it holds
	// LARGE_INTEGERs): SessionId at 8, SessionState at 12, SessionFlags at 16.
	if n < 20 {
		return false
	}
	b := unsafe.Slice(buf, 20)
	if binary.LittleEndian.Uint32(b[0:4]) != 1 {
		return false
	}
	return int32(binary.LittleEndian.Uint32(b[16:20])) == sessionStateLock
}

type slwBitmapInfoHeader struct {
	Size          uint32
	Width         int32
	Height        int32
	Planes        uint16
	BitCount      uint16
	Compression   uint32
	SizeImage     uint32
	XPelsPerMeter int32
	YPelsPerMeter int32
	ClrUsed       uint32
	ClrImportant  uint32
}

type slwCursorInfo struct {
	Size   uint32
	Flags  uint32
	Cursor uintptr
	X, Y   int32
}

type slwIconInfo struct {
	Icon     int32
	XHotspot uint32
	YHotspot uint32
	Mask     uintptr
	Color    uintptr
}

type slwBitmap struct {
	Type       int32
	Width      int32
	Height     int32
	WidthBytes int32
	Planes     uint16
	BitsPixel  uint16
	Bits       uintptr
}

func slwShot(req slwShotRequest) ([]byte, int, int, error) {
	if err := slwCheckDesktop(); err != nil {
		if slwSecureUp() {
			return slwSecureShot(req)
		}
		return nil, 0, 0, err
	}
	mon, err := slwMonitor(req.DisplayID)
	if err != nil {
		return nil, 0, 0, err
	}
	srcW, srcH := int(mon.Right-mon.Left), int(mon.Bottom-mon.Top)
	w, h := slwFit(srcW, srcH, req.MaxWidth)
	if w == 0 {
		return nil, 0, 0, errors.New("no display to capture")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	screen, _, _ := slwGetDC.Call(0)
	if screen == 0 {
		return nil, 0, 0, errors.New("no screen to capture (is anyone signed in at the computer?)")
	}
	defer slwReleaseDC.Call(0, screen)
	mem, _, _ := slwCreateCompatibleDC.Call(screen)
	if mem == 0 {
		return nil, 0, 0, errors.New("CreateCompatibleDC failed")
	}
	defer slwDeleteDC.Call(mem)
	bi := slwBitmapInfoHeader{Size: uint32(unsafe.Sizeof(slwBitmapInfoHeader{})), Width: int32(w), Height: -int32(h), Planes: 1, BitCount: 32}
	var bits unsafe.Pointer
	dib, _, _ := slwCreateDIBSection.Call(screen, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if dib == 0 || bits == nil {
		return nil, 0, 0, errors.New("CreateDIBSection failed")
	}
	defer slwDeleteObject.Call(dib)
	old, _, _ := slwSelectObject.Call(mem, dib)
	defer slwSelectObject.Call(mem, old)
	// No CAPTUREBLT: with it, every grab hides and redraws the pointer, so
	// a screen streamed at video rate made the cursor flicker on the
	// computer itself (X: @Xezn_w). The DWM composes layered windows into
	// the screen a plain blit reads (Windows 8 and later).
	const halftone, srcCopy = 4, 0x00CC0020
	slwSetStretchBltMode.Call(mem, halftone)
	slwSetBrushOrgEx.Call(mem, 0, 0, 0)
	if r, _, err := slwStretchBlt.Call(mem, 0, 0, uintptr(w), uintptr(h),
		screen, uintptr(mon.Left), uintptr(mon.Top), uintptr(srcW), uintptr(srcH), srcCopy); r == 0 {
		if slwCheckDesktop() != nil {
			if slwSecureUp() {
				return slwSecureShot(req)
			}
			return nil, 0, 0, errSlwLocked
		}
		return nil, 0, 0, fmt.Errorf("screen capture failed: %v", err)
	}
	if req.Cursor {
		slwDrawCursor(mem, mon, float64(w)/float64(srcW))
	}
	slwGdiFlush.Call()
	jpg, err := slwJPEG(unsafe.Slice((*byte)(bits), w*h*4), w, h, req.Quality)
	if err != nil {
		return nil, 0, 0, err
	}
	return jpg, w, h, nil
}

// slwJPEG encodes a top-down BGRA picture (a DIB's bits) at quality 0…1.
func slwJPEG(px []byte, w, h int, quality float64) ([]byte, error) {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i+3 < len(px) && i+3 < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = px[i+2], px[i+1], px[i], 255
	}
	q := int(quality*100 + 0.5)
	if q < 1 || q > 100 {
		q = 55
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: q}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// slwDrawCursor draws the pointer into the picture, scaled with it: GDI's
// grab leaves it out.
func slwDrawCursor(dc uintptr, mon slwRect, scale float64) {
	ci := slwCursorInfo{Size: uint32(unsafe.Sizeof(slwCursorInfo{}))}
	const cursorShowing = 1
	if r, _, _ := slwGetCursorInfo.Call(uintptr(unsafe.Pointer(&ci))); r == 0 || ci.Flags&cursorShowing == 0 || ci.Cursor == 0 {
		return
	}
	if ci.X < mon.Left || ci.X >= mon.Right || ci.Y < mon.Top || ci.Y >= mon.Bottom {
		return
	}
	var ii slwIconInfo
	if r, _, _ := slwGetIconInfo.Call(ci.Cursor, uintptr(unsafe.Pointer(&ii))); r == 0 {
		return
	}
	cw, ch := int32(32), int32(32)
	var bm slwBitmap
	if ii.Color != 0 {
		if r, _, _ := slwGetObjectW.Call(ii.Color, unsafe.Sizeof(bm), uintptr(unsafe.Pointer(&bm))); r != 0 {
			cw, ch = bm.Width, bm.Height
		}
	} else if ii.Mask != 0 {
		// A monochrome cursor's mask is the AND and XOR masks stacked.
		if r, _, _ := slwGetObjectW.Call(ii.Mask, unsafe.Sizeof(bm), uintptr(unsafe.Pointer(&bm))); r != 0 {
			cw, ch = bm.Width, bm.Height/2
		}
	}
	if ii.Color != 0 {
		slwDeleteObject.Call(ii.Color)
	}
	if ii.Mask != 0 {
		slwDeleteObject.Call(ii.Mask)
	}
	x := int32(float64(ci.X-mon.Left-int32(ii.XHotspot)) * scale)
	y := int32(float64(ci.Y-mon.Top-int32(ii.YHotspot)) * scale)
	sw, sh := max(1, int32(float64(cw)*scale+0.5)), max(1, int32(float64(ch)*scale+0.5))
	const diNormal = 3
	slwDrawIconEx.Call(dc, uintptr(x), uintptr(y), ci.Cursor, uintptr(sw), uintptr(sh), 0, 0, diNormal)
}

// INPUT, as SendInput takes it on 64-bit Windows: the union starts at 8 and
// every entry is 40 bytes.
type slwMouseInput struct {
	Type      uint32
	_         uint32
	DX, DY    int32
	MouseData uint32
	Flags     uint32
	Time      uint32
	Extra     uintptr
}

type slwKeyInput struct {
	Type  uint32
	_     uint32
	VK    uint16
	Scan  uint16
	Flags uint32
	Time  uint32
	Extra uintptr
	_     [8]byte
}

const (
	slwInputMouse    = 0
	slwInputKeyboard = 1

	slwMouseMove       = 0x0001
	slwMouseLeftDown   = 0x0002
	slwMouseLeftUp     = 0x0004
	slwMouseRightDown  = 0x0008
	slwMouseRightUp    = 0x0010
	slwMouseMiddleDown = 0x0020
	slwMouseMiddleUp   = 0x0040
	slwMouseWheel      = 0x0800
	slwMouseHWheel     = 0x1000
	slwMouseVirtual    = 0x4000
	slwMouseAbsolute   = 0x8000

	slwKeyExtended = 0x0001
	slwKeyUp       = 0x0002
	slwKeyUnicode  = 0x0004
)

func init() {
	if unsafe.Sizeof(slwMouseInput{}) != 40 || unsafe.Sizeof(slwKeyInput{}) != 40 {
		panic("sl_winscreen: INPUT is not 40 bytes on this architecture")
	}
}

func slwSendMouse(in []slwMouseInput) error {
	for i := range in {
		in[i].Type = slwInputMouse
	}
	return slwSend(unsafe.Pointer(&in[0]), len(in))
}

func slwSendKeys(in []slwKeyInput) error {
	if len(in) == 0 {
		return nil
	}
	for i := range in {
		in[i].Type = slwInputKeyboard
	}
	return slwSend(unsafe.Pointer(&in[0]), len(in))
}

func slwSend(p unsafe.Pointer, n int) error {
	// The lock screen, the sign-in box, a UAC prompt: the service's agent
	// can drive them, this app can't (its input would be dropped).
	if slwCheckDesktop() != nil {
		if slwSecureUp() {
			return slwSecureSend(p, n, false)
		}
		return errSlwLocked
	}
	r, _, err := slwSendInput.Call(uintptr(n), uintptr(p), 40)
	if int(r) == n {
		return nil
	}
	if slwCheckDesktop() != nil {
		if slwSecureUp() {
			return slwSecureSend(p, n, false)
		}
		return errSlwLocked
	}
	// UIPI: the window in front runs as administrator and this app does
	// not. The agent (SYSTEM) may drive it.
	if slwSecureUp() {
		return slwSecureSend(p, n, false)
	}
	return fmt.Errorf("Windows refused the input (a window running as administrator is in front?): %v", err)
}

// slwTarget is the rect the input's fractions are of, in physical pixels:
// the window's frame when it names one (and that window), else the display.
func slwTarget(args slwInputArgs) (slwRect, uintptr, error) {
	if args.WindowID == nil {
		mon, err := slwMonitor(args.DisplayID)
		return mon, 0, err
	}
	h, err := slwLiveWindow(*args.WindowID, false)
	if err != nil {
		return slwRect{}, 0, err
	}
	frame, ok := slwFrame(h)
	if !ok {
		return slwRect{}, 0, errSlwWindowClosed
	}
	return frame, h, nil
}

// slwAt is a fraction of rect as SendInput's absolute coordinates on the
// virtual desktop (0…65535 across it), and the pixel it lands on.
func slwAt(rect slwRect, fx, fy float64) (slwMouseInput, int32, int32, error) {
	px := slwFrac(rect.Left, rect.Right-rect.Left, fx)
	py := slwFrac(rect.Top, rect.Bottom-rect.Top, fy)
	const smXVirtual, smYVirtual, smCXVirtual, smCYVirtual = 76, 77, 78, 79
	metric := func(i uintptr) int32 { r, _, _ := slwGetSystemMetrics.Call(i); return int32(r) }
	vx, vy, vw, vh := metric(smXVirtual), metric(smYVirtual), metric(smCXVirtual), metric(smCYVirtual)
	if vw <= 1 || vh <= 1 {
		return slwMouseInput{}, 0, 0, errors.New("no screen to control")
	}
	nx := (int64(px-vx)*65535 + int64(vw-1)/2) / int64(vw-1)
	ny := (int64(py-vy)*65535 + int64(vh-1)/2) / int64(vh-1)
	return slwMouseInput{DX: int32(nx), DY: int32(ny), Flags: slwMouseMove | slwMouseAbsolute | slwMouseVirtual}, px, py, nil
}

var (
	slwWheelMu sync.Mutex
	slwWheelAt slwWheel
)

func slwButtons(button string) (down, up uint32) {
	switch button {
	case "right":
		return slwMouseRightDown, slwMouseRightUp
	case "middle":
		return slwMouseMiddleDown, slwMouseMiddleUp
	}
	return slwMouseLeftDown, slwMouseLeftUp
}

func slwInput(args slwInputArgs) error {
	switch args.Kind {
	case "pointer":
		rect, win, err := slwTarget(args)
		if err != nil {
			return err
		}
		move, px, py, err := slwAt(rect, args.X, args.Y)
		if err != nil {
			return err
		}
		// A press lands on what is at the point: the window, not
		// whatever covers it (the picture shows it uncovered).
		if win != 0 && args.Action != "move" && args.Action != "up" {
			if err := slwEnsureFrontAt(win, px, py); err != nil {
				return err
			}
		}
		press := func(button string, times int) []slwMouseInput {
			down, up := slwButtons(button)
			out := []slwMouseInput{move}
			for range times {
				out = append(out, slwMouseInput{Flags: down}, slwMouseInput{Flags: up})
			}
			return out
		}
		switch args.Action {
		case "move":
			return slwSendMouse([]slwMouseInput{move})
		case "down":
			down, _ := slwButtons(args.Button)
			return slwSendMouse([]slwMouseInput{move, {Flags: down}})
		case "up":
			_, up := slwButtons(args.Button)
			return slwSendMouse([]slwMouseInput{move, {Flags: up}})
		case "click":
			return slwSendMouse(press(args.Button, 1))
		case "double":
			return slwSendMouse(press("left", 2))
		case "right":
			return slwSendMouse(press("right", 1))
		case "middle":
			return slwSendMouse(press("middle", 1))
		}
		return nil
	case "scroll":
		rect, _, err := slwTarget(args)
		if err != nil {
			return err
		}
		move, _, _, err := slwAt(rect, args.X, args.Y)
		if err != nil {
			return err
		}
		slwWheelMu.Lock()
		v, h := slwWheelAt.step(args.DX, args.DY)
		slwWheelMu.Unlock()
		in := []slwMouseInput{move}
		if v != 0 {
			in = append(in, slwMouseInput{Flags: slwMouseWheel, MouseData: uint32(v)})
		}
		if h != 0 {
			in = append(in, slwMouseInput{Flags: slwMouseHWheel, MouseData: uint32(h)})
		}
		if len(in) == 1 {
			return nil
		}
		return slwSendMouse(in)
	case "key", "text":
		// Keys go to the window in front: make it this one.
		if args.WindowID != nil {
			h, err := slwLiveWindow(*args.WindowID, false)
			if err != nil {
				return err
			}
			slwEnsureForeground(h)
		}
	}
	switch args.Kind {
	case "key":
		mods, vk, ok := slwCombo(args.Key)
		if !ok {
			return fmt.Errorf("Unknown key: %s", args.Key)
		}
		key := func(vk uint16, up bool) slwKeyInput {
			k := slwKeyInput{VK: vk}
			if slwExtendedKey(vk) {
				k.Flags |= slwKeyExtended
			}
			if up {
				k.Flags |= slwKeyUp
			}
			return k
		}
		var in []slwKeyInput
		for _, m := range mods {
			in = append(in, key(m, false))
		}
		in = append(in, key(vk, false), key(vk, true))
		for i := len(mods) - 1; i >= 0; i-- {
			in = append(in, key(mods[i], true))
		}
		return slwSendKeys(in)
	case "text":
		var in []slwKeyInput
		for _, u := range slwTextUnits(args.Text) {
			if u < 0 {
				vk := uint16(-u)
				in = append(in, slwKeyInput{VK: vk}, slwKeyInput{VK: vk, Flags: slwKeyUp})
				continue
			}
			in = append(in, slwKeyInput{Scan: uint16(u), Flags: slwKeyUnicode}, slwKeyInput{Scan: uint16(u), Flags: slwKeyUnicode | slwKeyUp})
		}
		return slwSendKeys(in)
	case "scroll_to":
		return nil // the macOS helper's (accessibility): nothing to move here
	}
	return fmt.Errorf("unknown input: %s", args.Kind)
}
