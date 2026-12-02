//go:build windows

package app

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/png"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

// One window for the phone (sl_winwindow.go), through syscall like the
// display's grabs: EnumWindows lists them in z-order, DWM says where each
// one's visible frame is and whether it is cloaked, PrintWindow draws one
// alone (covered or not), and the foreground rules decide how it is
// brought in front.

var (
	slwDwmapi   = syscall.NewLazyDLL("dwmapi.dll")
	slwKernel32 = syscall.NewLazyDLL("kernel32.dll")
	slwVersion  = syscall.NewLazyDLL("version.dll")
	slwShcore   = syscall.NewLazyDLL("shcore.dll")

	slwEnumWindows                  = slwUser32.NewProc("EnumWindows")
	slwIsWindow                     = slwUser32.NewProc("IsWindow")
	slwIsWindowVisible              = slwUser32.NewProc("IsWindowVisible")
	slwIsIconic                     = slwUser32.NewProc("IsIconic")
	slwIsHungAppWindow              = slwUser32.NewProc("IsHungAppWindow")
	slwGetWindowLongPtrW            = slwUser32.NewProc("GetWindowLongPtrW")
	slwGetWindow                    = slwUser32.NewProc("GetWindow")
	slwGetWindowTextW               = slwUser32.NewProc("GetWindowTextW")
	slwGetWindowTextLengthW         = slwUser32.NewProc("GetWindowTextLengthW")
	slwGetClassNameW                = slwUser32.NewProc("GetClassNameW")
	slwGetWindowThreadProcessID     = slwUser32.NewProc("GetWindowThreadProcessId")
	slwGetForegroundWindow          = slwUser32.NewProc("GetForegroundWindow")
	slwSetForegroundWindow          = slwUser32.NewProc("SetForegroundWindow")
	slwShowWindow                   = slwUser32.NewProc("ShowWindow")
	slwGetAncestor                  = slwUser32.NewProc("GetAncestor")
	slwWindowFromPoint              = slwUser32.NewProc("WindowFromPoint")
	slwMonitorFromWindow            = slwUser32.NewProc("MonitorFromWindow")
	slwGetWindowRect                = slwUser32.NewProc("GetWindowRect")
	slwPrintWindow                  = slwUser32.NewProc("PrintWindow")
	slwFindWindowExW                = slwUser32.NewProc("FindWindowExW")
	slwSendMessageTimeoutW          = slwUser32.NewProc("SendMessageTimeoutW")
	slwPostMessageW                 = slwUser32.NewProc("PostMessageW")
	slwGetClassLongPtrW             = slwUser32.NewProc("GetClassLongPtrW")
	slwPrivateExtractIconsW         = slwUser32.NewProc("PrivateExtractIconsW")
	slwDestroyIcon                  = slwUser32.NewProc("DestroyIcon")
	slwGetWindowDpiAwarenessContext = slwUser32.NewProc("GetWindowDpiAwarenessContext")
	slwSetThreadDpiAwarenessContext = slwUser32.NewProc("SetThreadDpiAwarenessContext")
	slwDwmGetWindowAttribute        = slwDwmapi.NewProc("DwmGetWindowAttribute")
	slwOpenProcess                  = slwKernel32.NewProc("OpenProcess")
	slwCloseHandle                  = slwKernel32.NewProc("CloseHandle")
	slwQueryFullProcessImageNameW   = slwKernel32.NewProc("QueryFullProcessImageNameW")
	slwGetFileVersionInfoSizeW      = slwVersion.NewProc("GetFileVersionInfoSizeW")
	slwGetFileVersionInfoW          = slwVersion.NewProc("GetFileVersionInfoW")
	slwVerQueryValueW               = slwVersion.NewProc("VerQueryValueW")
	slwGetDpiForMonitor             = slwShcore.NewProc("GetDpiForMonitor")

	slwEnumWindowsOnce     sync.Once
	slwEnumWindowsCallback uintptr
	slwEnumWindowsMu       sync.Mutex
	slwEnumWindowsSink     func(uintptr)

	// What each executable is called and its icon, by path.
	slwAppNames sync.Map // string -> string
	slwAppIcons sync.Map // string -> string (base64 PNG, maybe "")
)

const (
	slwGWLStyle   = -16
	slwGWLExStyle = -20
	slwGWOwner    = 4
	slwGARoot     = 2
	slwGARootOwn  = 3

	slwDWMExtendedFrameBounds = 9
	slwDWMCloaked             = 14

	slwSWRestore            = 9
	slwPWRenderFullContent  = 2
	slwMonitorDefaultNear   = 2
	slwProcessQueryLimited  = 0x1000
	slwWMGetIcon            = 0x007F
	slwIconBig              = 1
	slwSMTOAbortIfHung      = 0x0002
	slwGCLPHIcon            = -14
	slwIconSide             = 64
	slwThumbQuality         = 0.6
	slwRaiseSettle          = 120 * time.Millisecond
	slwFrameHostClass       = "ApplicationFrameWindow"
	slwFrameHostCoreWindow  = "Windows.UI.Core.CoreWindow"
	slwDIBSentinel          = 0x01_9B_57_13 // BGRA 13 57 9B 01: no window draws alpha 1
	slwSrcCopy              = 0x00CC0020    // no CAPTUREBLT: it flickers the pointer (slwShot)
	slwHalftone             = 4
	slwDINormal             = 3
	slwMaxProcessPathLength = 1024
)

// slwIndex passes a negative index (GWL_STYLE, GCLP_HICON) as the int it is.
func slwIndex(i int) uintptr { return uintptr(i) }

func slwCall(p *syscall.LazyProc, args ...uintptr) uintptr {
	r, _, _ := p.Call(args...)
	return r
}

// slwTopWindows is every top-level window, front to back.
func slwTopWindows() []uintptr {
	slwEnumWindowsOnce.Do(func() {
		slwEnumWindowsCallback = syscall.NewCallback(func(h, _ uintptr) uintptr {
			if slwEnumWindowsSink != nil {
				slwEnumWindowsSink(h)
			}
			return 1
		})
	})
	slwEnumWindowsMu.Lock()
	defer slwEnumWindowsMu.Unlock()
	var out []uintptr
	slwEnumWindowsSink = func(h uintptr) { out = append(out, h) }
	slwEnumWindows.Call(slwEnumWindowsCallback, 0)
	slwEnumWindowsSink = nil
	return out
}

func slwCloaked(h uintptr) bool {
	var v uint32
	r := slwCall(slwDwmGetWindowAttribute, h, slwDWMCloaked, uintptr(unsafe.Pointer(&v)), unsafe.Sizeof(v))
	return r == 0 && v != 0
}

// slwFrame is the window's visible frame in physical pixels (its rect
// without the invisible resize borders).
func slwFrame(h uintptr) (slwRect, bool) {
	var r slwRect
	if slwCall(slwDwmGetWindowAttribute, h, slwDWMExtendedFrameBounds, uintptr(unsafe.Pointer(&r)), unsafe.Sizeof(r)) == 0 &&
		r.Right > r.Left && r.Bottom > r.Top {
		return r, true
	}
	if slwCall(slwGetWindowRect, h, uintptr(unsafe.Pointer(&r))) == 0 {
		return slwRect{}, false
	}
	return r, r.Right > r.Left && r.Bottom > r.Top
}

func slwWindowText(h uintptr) string {
	n := int(slwCall(slwGetWindowTextLengthW, h))
	if n <= 0 {
		return ""
	}
	buf := make([]uint16, n+1)
	slwCall(slwGetWindowTextW, h, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return syscall.UTF16ToString(buf)
}

func slwWindowClass(h uintptr) string {
	var buf [256]uint16
	slwCall(slwGetClassNameW, h, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return syscall.UTF16ToString(buf[:])
}

func slwWindowPID(h uintptr) uint32 {
	var pid uint32
	slwCall(slwGetWindowThreadProcessID, h, uintptr(unsafe.Pointer(&pid)))
	return pid
}

// slwMonitorOf is the monitor most of the window is on, and its DPI.
func slwMonitorOf(h uintptr) (uintptr, int) {
	mon := slwCall(slwMonitorFromWindow, h, slwMonitorDefaultNear)
	if mon != 0 && slwGetDpiForMonitor.Find() == nil {
		var dx, dy uint32
		if slwCall(slwGetDpiForMonitor, mon, 0, uintptr(unsafe.Pointer(&dx)), uintptr(unsafe.Pointer(&dy))) == 0 && dx != 0 {
			return mon, int(dx)
		}
	}
	return mon, 96
}

// slwLiveWindow is id as a window still on screen: window_closed once it
// is destroyed, hidden, cloaked (another virtual desktop) or, unless
// iconic is allowed, minimised.
func slwLiveWindow(id int64, iconic bool) (uintptr, error) {
	h := uintptr(id)
	if id <= 0 || slwCall(slwIsWindow, h) == 0 || slwCall(slwIsWindowVisible, h) == 0 || slwCloaked(h) {
		return 0, errSlwWindowClosed
	}
	if !iconic && slwCall(slwIsIconic, h) != 0 {
		return 0, errSlwWindowClosed
	}
	return h, nil
}

// slwOwnerPID is the process that owns what the window shows: a Store
// app's frame belongs to ApplicationFrameHost, its content to the app.
func slwOwnerPID(h uintptr, class string) uint32 {
	pid := slwWindowPID(h)
	if class == slwFrameHostClass {
		name, _ := syscall.UTF16PtrFromString(slwFrameHostCoreWindow)
		if child := slwCall(slwFindWindowExW, h, 0, uintptr(unsafe.Pointer(name)), 0); child != 0 {
			if p := slwWindowPID(child); p != 0 {
				pid = p
			}
		}
	}
	return pid
}

func slwExePath(pid uint32) string {
	p := slwCall(slwOpenProcess, slwProcessQueryLimited, 0, uintptr(pid))
	if p == 0 {
		return ""
	}
	defer slwCloseHandle.Call(p)
	buf := make([]uint16, slwMaxProcessPathLength)
	n := uint32(len(buf))
	if slwCall(slwQueryFullProcessImageNameW, p, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n))) == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:n])
}

// slwFileDescription is the executable's FileDescription, "" without one.
func slwFileDescription(exe string) string {
	path, err := syscall.UTF16PtrFromString(exe)
	if err != nil {
		return ""
	}
	size := slwCall(slwGetFileVersionInfoSizeW, uintptr(unsafe.Pointer(path)), 0)
	if size == 0 {
		return ""
	}
	data := make([]byte, size)
	if slwCall(slwGetFileVersionInfoW, uintptr(unsafe.Pointer(path)), 0, size, uintptr(unsafe.Pointer(&data[0]))) == 0 {
		return ""
	}
	query := func(key string) (unsafe.Pointer, uint32) {
		k, _ := syscall.UTF16PtrFromString(key)
		var p unsafe.Pointer
		var n uint32
		if slwCall(slwVerQueryValueW, uintptr(unsafe.Pointer(&data[0])), uintptr(unsafe.Pointer(k)), uintptr(unsafe.Pointer(&p)), uintptr(unsafe.Pointer(&n))) == 0 {
			return nil, 0
		}
		return p, n
	}
	keys := []string{}
	if p, n := query(`\VarFileInfo\Translation`); p != nil && n >= 4 {
		t := unsafe.Slice((*uint16)(p), 2)
		keys = append(keys, fmt.Sprintf(`\StringFileInfo\%04x%04x\FileDescription`, t[0], t[1]))
	}
	keys = append(keys, `\StringFileInfo\040904b0\FileDescription`, `\StringFileInfo\040904e4\FileDescription`)
	for _, key := range keys {
		if p, n := query(key); p != nil && n > 0 {
			if s := syscall.UTF16ToString(unsafe.Slice((*uint16)(p), n)); s != "" {
				runtime.KeepAlive(data)
				return s
			}
		}
	}
	runtime.KeepAlive(data)
	return ""
}

func slwAppNameOf(exe string) string {
	if exe == "" {
		return slwAppName("", "")
	}
	if v, ok := slwAppNames.Load(exe); ok {
		return v.(string)
	}
	name := slwAppName(slwFileDescription(exe), exe)
	slwAppNames.Store(exe, name)
	return name
}

// slwWin is a window and whose it is.
type slwWin struct {
	h     uintptr
	class string
	pid   uint32
	exe   string
}

func slwWinOf(h uintptr) slwWin {
	class := slwWindowClass(h)
	pid := slwOwnerPID(h, class)
	return slwWin{h: h, class: class, pid: pid, exe: slwExePath(pid)}
}

// slwInfoOf is where w is now, in DIPs of its monitor.
func slwInfoOf(w slwWin, frame slwRect) slwWindowInfo {
	mon, dpi := slwMonitorOf(w.h)
	return slwWindowInfo{
		App:       slwAppNameOf(w.exe),
		Title:     slwWindowText(w.h),
		X:         slwToDIP(frame.Left, dpi),
		Y:         slwToDIP(frame.Top, dpi),
		Width:     slwToDIP(frame.Right-frame.Left, dpi),
		Height:    slwToDIP(frame.Bottom-frame.Top, dpi),
		DisplayID: int64(mon),
	}
}

func slwWindows(req slwWindowsRequest) ([]slwWindowRow, error) {
	if err := slwCheckDesktop(); err != nil {
		return nil, err
	}
	fg := slwCall(slwGetForegroundWindow)
	fgRoot := uintptr(0)
	if fg != 0 {
		fgRoot = slwCall(slwGetAncestor, fg, slwGARootOwn)
	}
	focusedSeen := false
	var rows []slwWindowRow
	for _, h := range slwTopWindows() {
		if len(rows) >= slwMaxWindows {
			break
		}
		if slwCall(slwIsWindowVisible, h) == 0 {
			continue
		}
		frame, ok := slwFrame(h)
		if !ok {
			continue
		}
		_, dpi := slwMonitorOf(h)
		c := slwWindowCandidate{
			Visible: true,
			Iconic:  slwCall(slwIsIconic, h) != 0,
			Cloaked: slwCloaked(h),
			Owned:   slwCall(slwGetWindow, h, slwGWOwner) != 0,
			Style:   uint32(slwCall(slwGetWindowLongPtrW, h, slwIndex(slwGWLStyle))),
			ExStyle: uint32(slwCall(slwGetWindowLongPtrW, h, slwIndex(slwGWLExStyle))),
			Class:   slwWindowClass(h),
			Title:   slwWindowText(h),
			Width:   slwToDIP(frame.Right-frame.Left, dpi),
			Height:  slwToDIP(frame.Bottom-frame.Top, dpi),
		}
		if !slwListable(c) {
			continue
		}
		w := slwWinOf(h)
		info := slwInfoOf(w, frame)
		row := slwWindowRow{
			ID: int64(h), PID: int(w.pid), App: info.App, Title: info.Title,
			X: info.X, Y: info.Y, Width: info.Width, Height: info.Height, DisplayID: info.DisplayID,
		}
		if !focusedSeen && fg != 0 && (h == fg || h == fgRoot) {
			row.Focused, focusedSeen = true, true
		}
		if req.Icons {
			row.Icon = slwIconFor(w)
		}
		if req.ThumbWidth > 0 {
			tw, th := slwFit(int(frame.Right-frame.Left), int(frame.Bottom-frame.Top), req.ThumbWidth)
			if px, err := slwWindowPixels(h, frame, tw, th, false); err == nil {
				if jpg, err := slwJPEG(px, tw, th, slwThumbQuality); err == nil {
					row.Thumb, row.ThumbWidth, row.ThumbHeight = base64.StdEncoding.EncodeToString(jpg), tw, th
				}
			}
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func slwShotWindow(req slwShotRequest) ([]byte, int, int, slwWindowInfo, error) {
	if err := slwCheckDesktop(); err != nil {
		return nil, 0, 0, slwWindowInfo{}, err
	}
	h, err := slwLiveWindow(*req.WindowID, false)
	if err != nil {
		return nil, 0, 0, slwWindowInfo{}, err
	}
	frame, ok := slwFrame(h)
	if !ok {
		return nil, 0, 0, slwWindowInfo{}, errSlwWindowClosed
	}
	w, ht := slwFit(int(frame.Right-frame.Left), int(frame.Bottom-frame.Top), req.MaxWidth)
	px, err := slwWindowPixels(h, frame, w, ht, req.Cursor)
	if err != nil {
		return nil, 0, 0, slwWindowInfo{}, err
	}
	jpg, err := slwJPEG(px, w, ht, req.Quality)
	if err != nil {
		return nil, 0, 0, slwWindowInfo{}, err
	}
	return jpg, w, ht, slwInfoOf(slwWinOf(h), frame), nil
}

// slwDIB is a top-down 32-bit DIB of w×h selected into a new memory DC;
// free undoes all of it.
func slwDIB(screen uintptr, w, h int) (dc uintptr, px []byte, free func(), err error) {
	dc = slwCall(slwCreateCompatibleDC, screen)
	if dc == 0 {
		return 0, nil, nil, errors.New("CreateCompatibleDC failed")
	}
	bi := slwBitmapInfoHeader{Size: uint32(unsafe.Sizeof(slwBitmapInfoHeader{})), Width: int32(w), Height: -int32(h), Planes: 1, BitCount: 32}
	var bits unsafe.Pointer
	dib := slwCall(slwCreateDIBSection, screen, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if dib == 0 || bits == nil {
		slwDeleteDC.Call(dc)
		return 0, nil, nil, errors.New("CreateDIBSection failed")
	}
	old := slwCall(slwSelectObject, dc, dib)
	return dc, unsafe.Slice((*byte)(bits), w*h*4), func() {
		slwSelectObject.Call(dc, old)
		slwDeleteObject.Call(dib)
		slwDeleteDC.Call(dc)
	}, nil
}

// slwVirtualRect is the window's rect as the window itself sees it: a
// DPI-unaware window draws (and PrintWindow hands back) its picture at
// that size, smaller than its physical one on a scaled monitor.
func slwVirtualRect(h uintptr) (slwRect, bool) {
	if slwGetWindowDpiAwarenessContext.Find() != nil || slwSetThreadDpiAwarenessContext.Find() != nil {
		return slwRect{}, false
	}
	ctx := slwCall(slwGetWindowDpiAwarenessContext, h)
	if ctx == 0 {
		return slwRect{}, false
	}
	old := slwCall(slwSetThreadDpiAwarenessContext, ctx)
	if old == 0 {
		return slwRect{}, false
	}
	var r slwRect
	ok := slwCall(slwGetWindowRect, h, uintptr(unsafe.Pointer(&r))) != 0
	slwCall(slwSetThreadDpiAwarenessContext, old)
	return r, ok && r.Right > r.Left && r.Bottom > r.Top
}

// slwWindowPixels is the window's frame drawn at w×h, top-down BGRA: by
// PrintWindow, which draws the window alone even under others, or (a hung
// window, one PrintWindow can't draw) the screen where its frame is.
func slwWindowPixels(h uintptr, frame slwRect, w, ht int, cursor bool) ([]byte, error) {
	if w <= 0 || ht <= 0 {
		return nil, errSlwWindowClosed
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	screen := slwCall(slwGetDC, 0)
	if screen == 0 {
		return nil, errors.New("no screen to capture (is anyone signed in at the computer?)")
	}
	defer slwReleaseDC.Call(0, screen)
	dst, dstPx, freeDst, err := slwDIB(screen, w, ht)
	if err != nil {
		return nil, err
	}
	defer freeDst()
	slwSetStretchBltMode.Call(dst, slwHalftone)
	slwSetBrushOrgEx.Call(dst, 0, 0, 0)
	srcW, srcH := frame.Right-frame.Left, frame.Bottom-frame.Top
	printed := false
	var wr slwRect
	if slwCall(slwIsHungAppWindow, h) == 0 && slwCall(slwGetWindowRect, h, uintptr(unsafe.Pointer(&wr))) != 0 && wr.Right > wr.Left && wr.Bottom > wr.Top {
		ww, wh := int(wr.Right-wr.Left), int(wr.Bottom-wr.Top)
		if full, fullPx, freeFull, err := slwDIB(screen, ww, wh); err == nil {
			// A pixel at the frame's far corner says whether PrintWindow drew
			// the window at its physical size or, DPI-unaware, smaller.
			cx, cy := int(frame.Right-wr.Left)-2, int(frame.Bottom-wr.Top)-2
			corner := -1
			if cx >= 0 && cy >= 0 && cx < ww && cy < wh {
				corner = (cy*ww + cx) * 4
				*(*uint32)(unsafe.Pointer(&fullPx[corner])) = slwDIBSentinel
			}
			if slwCall(slwPrintWindow, h, full, slwPWRenderFullContent) != 0 {
				slwGdiFlush.Call()
				ox, oy, sw, sh := frame.Left-wr.Left, frame.Top-wr.Top, srcW, srcH
				drawn := corner < 0 || *(*uint32)(unsafe.Pointer(&fullPx[corner])) != slwDIBSentinel
				if !drawn {
					if vr, ok := slwVirtualRect(h); ok && vr.Right-vr.Left < wr.Right-wr.Left {
						// Scaled down by the window's own DPI: map the frame into it.
						r := float64(vr.Right-vr.Left) / float64(wr.Right-wr.Left)
						ox, oy = int32(float64(ox)*r), int32(float64(oy)*r)
						sw, sh = max(1, int32(float64(sw)*r)), max(1, int32(float64(sh)*r))
						drawn = true
					}
				}
				if drawn {
					printed = slwCall(slwStretchBlt, dst, 0, 0, uintptr(w), uintptr(ht),
						full, uintptr(ox), uintptr(oy), uintptr(sw), uintptr(sh), slwSrcCopy) != 0
				}
			}
			freeFull()
		}
	}
	if !printed {
		if slwCall(slwStretchBlt, dst, 0, 0, uintptr(w), uintptr(ht),
			screen, uintptr(frame.Left), uintptr(frame.Top), uintptr(srcW), uintptr(srcH), slwSrcCopy) == 0 {
			if slwCheckDesktop() != nil {
				return nil, errSlwLocked
			}
			return nil, errors.New("window capture failed")
		}
	}
	if cursor {
		slwDrawCursor(dst, frame, float64(w)/float64(srcW))
	}
	slwGdiFlush.Call()
	return append([]byte(nil), dstPx...), nil
}

// slwIconFor is the app's icon as a 64 px PNG, base64 (the helper's
// format): the executable's own at that size, else the one the window shows.
func slwIconFor(w slwWin) string {
	if w.exe != "" {
		if v, ok := slwAppIcons.Load(w.exe); ok {
			return v.(string)
		}
	}
	var icon uintptr
	owned := false
	if w.exe != "" {
		if path, err := syscall.UTF16PtrFromString(w.exe); err == nil {
			var hi uintptr
			n := slwCall(slwPrivateExtractIconsW, uintptr(unsafe.Pointer(path)), 0, slwIconSide, slwIconSide, uintptr(unsafe.Pointer(&hi)), 0, 1, 0)
			if n > 0 && n != 0xFFFFFFFF && hi != 0 {
				icon, owned = hi, true
			}
		}
	}
	if icon == 0 {
		var res uintptr
		if slwCall(slwSendMessageTimeoutW, w.h, slwWMGetIcon, slwIconBig, 0, slwSMTOAbortIfHung, 200, uintptr(unsafe.Pointer(&res))) != 0 {
			icon = res
		}
	}
	if icon == 0 {
		icon = slwCall(slwGetClassLongPtrW, w.h, slwIndex(slwGCLPHIcon))
	}
	out := ""
	if icon != 0 {
		out = slwIconPNG(icon, slwIconSide)
	}
	if owned {
		slwDestroyIcon.Call(icon)
	}
	if w.exe != "" && owned {
		slwAppIcons.Store(w.exe, out)
	}
	return out
}

// slwIconPNG draws icon at side×side on black and on white and keeps what
// differs as its alpha (slwUnblend), PNG-encoded, base64.
func slwIconPNG(icon uintptr, side int) string {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	screen := slwCall(slwGetDC, 0)
	if screen == 0 {
		return ""
	}
	defer slwReleaseDC.Call(0, screen)
	draw := func(bg byte) []byte {
		dc, px, free, err := slwDIB(screen, side, side)
		if err != nil {
			return nil
		}
		defer free()
		for i := range px {
			px[i] = bg
		}
		if slwCall(slwDrawIconEx, dc, 0, 0, icon, uintptr(side), uintptr(side), 0, 0, slwDINormal) == 0 {
			return nil
		}
		slwGdiFlush.Call()
		return append([]byte(nil), px...)
	}
	black, white := draw(0), draw(0xFF)
	if black == nil || white == nil {
		return ""
	}
	img := &image.NRGBA{Pix: slwUnblend(black, white), Stride: side * 4, Rect: image.Rect(0, 0, side, side)}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return ""
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

// slwForegroundIs says whether the window in front is h or one of its own
// (a dialog, a menu it owns).
func slwForegroundIs(h uintptr) bool {
	fg := slwCall(slwGetForegroundWindow)
	return fg != 0 && (fg == h || slwCall(slwGetAncestor, fg, slwGARootOwn) == h)
}

// slwBringForward restores h when minimised and puts it in front. Windows
// lets a process take the foreground only when it had the last input; one
// empty input of its own gives it that (PowerToys does the same).
func slwBringForward(h uintptr) {
	if slwCall(slwIsIconic, h) != 0 {
		slwCall(slwShowWindow, h, slwSWRestore)
	}
	if slwForegroundIs(h) {
		return
	}
	if slwCall(slwSetForegroundWindow, h) != 0 && slwForegroundIs(h) {
		return
	}
	_ = slwSendMouse([]slwMouseInput{{}})
	slwCall(slwSetForegroundWindow, h)
}

func slwFocusWindow(id int64) error {
	if err := slwCheckDesktop(); err != nil {
		return err
	}
	h, err := slwLiveWindow(id, true)
	if err != nil {
		return err
	}
	slwBringForward(h)
	return nil
}

// WM_SYSCOMMAND with SC_CLOSE is what the title bar's x sends: an app that
// keeps running in the tray, or asks to save first, does it as it would
// for a click there.
const (
	slwWMSysCommand = 0x0112
	slwSCClose      = 0xF060
)

// errSlwCloseDenied: Windows keeps an app run as administrator from being
// told anything by one that is not (UIPI).
var errSlwCloseDenied = errors.New("Windows doesn't let Alma close a window of an app that runs as administrator")

func slwCloseWindow(id int64) error {
	if err := slwCheckDesktop(); err != nil {
		return err
	}
	h, err := slwLiveWindow(id, true)
	if err != nil {
		return err
	}
	if r, _, _ := slwPostMessageW.Call(h, slwWMSysCommand, slwSCClose, 0); r == 0 {
		return errSlwCloseDenied
	}
	return nil
}

// slwEnsureFrontAt raises h before a press at (x, y) when something else
// is there: the phone sees the window whole, and taps what it sees. A
// system prompt's dimming over the desktop is errSlwSystemPrompt: nothing
// under it takes the press, raised or not.
func slwEnsureFrontAt(h uintptr, x, y int32) error {
	at := slwCall(slwWindowFromPoint, uintptr(uint32(x))|uintptr(uint32(y))<<32)
	if at == 0 {
		return nil
	}
	root := slwCall(slwGetAncestor, at, slwGARoot)
	if root == h || slwCall(slwGetAncestor, at, slwGARootOwn) == h {
		return nil
	}
	if slwWindowClass(root) == "Shell_SystemDim" {
		return errSlwSystemPrompt
	}
	slwBringForward(h)
	time.Sleep(slwRaiseSettle)
	return nil
}

// slwEnsureForeground puts h in front before keys, unless its app already
// is (a dialog of its own has the keyboard).
func slwEnsureForeground(h uintptr) {
	if slwForegroundIs(h) {
		return
	}
	if fg := slwCall(slwGetForegroundWindow); fg != 0 && slwWindowPID(fg) == slwWindowPID(h) {
		return
	}
	slwBringForward(h)
	time.Sleep(slwRaiseSettle)
}
