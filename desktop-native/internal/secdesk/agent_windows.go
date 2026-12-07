//go:build windows

package secdesk

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The agent: SYSTEM, in the console session, started by the service with
// its stdin and stdout as the line to it. Every request is served on one
// OS thread, which is attached to the input desktop of the moment first.

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	wtsapi32 = windows.NewLazySystemDLL("wtsapi32.dll")

	pOpenInputDesktop        = user32.NewProc("OpenInputDesktop")
	pSetThreadDesktop        = user32.NewProc("SetThreadDesktop")
	pCloseDesktop            = user32.NewProc("CloseDesktop")
	pGetUserObjectInfo       = user32.NewProc("GetUserObjectInformationW")
	pOpenWindowStation       = user32.NewProc("OpenWindowStationW")
	pSetProcessWindowStation = user32.NewProc("SetProcessWindowStation")
	pSetDpiAwarenessContext  = user32.NewProc("SetProcessDpiAwarenessContext")
	pGetDC                   = user32.NewProc("GetDC")
	pReleaseDC               = user32.NewProc("ReleaseDC")
	pSendInput               = user32.NewProc("SendInput")
	pGetCursorInfo           = user32.NewProc("GetCursorInfo")
	pGetIconInfo             = user32.NewProc("GetIconInfo")
	pDrawIconEx              = user32.NewProc("DrawIconEx")
	pCreateCompatibleDC      = gdi32.NewProc("CreateCompatibleDC")
	pDeleteDC                = gdi32.NewProc("DeleteDC")
	pCreateDIBSection        = gdi32.NewProc("CreateDIBSection")
	pSelectObject            = gdi32.NewProc("SelectObject")
	pDeleteObject            = gdi32.NewProc("DeleteObject")
	pStretchBlt              = gdi32.NewProc("StretchBlt")
	pSetStretchBltMode       = gdi32.NewProc("SetStretchBltMode")
	pSetBrushOrgEx           = gdi32.NewProc("SetBrushOrgEx")
	pGdiFlush                = gdi32.NewProc("GdiFlush")
	pGetObjectW              = gdi32.NewProc("GetObjectW")
	pWTSQuerySessionInfo     = wtsapi32.NewProc("WTSQuerySessionInformationW")
	pWTSFreeMemory           = wtsapi32.NewProc("WTSFreeMemory")
)

// RunAgent serves the service on stdin/stdout until stdin closes.
func RunAgent() error {
	runtime.LockOSThread()
	// Physical pixels everywhere, as the app (per-monitor aware) has them.
	setDPIAware()
	// The interactive window station, whatever the service's was.
	if ws, _, _ := pOpenWindowStation.Call(uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("WinSta0"))), 0, 0x37F /* WINSTA_ALL_ACCESS */); ws != 0 {
		pSetProcessWindowStation.Call(ws)
	}
	var session uint32
	_ = windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &session)
	a := &agent{session: session}
	in := bufio.NewReaderSize(os.Stdin, 64<<10)
	out := bufio.NewWriterSize(os.Stdout, 1<<20)
	for {
		op, body, err := ReadRequest(in)
		if err != nil {
			return err // the service is gone
		}
		reply, err := a.handle(op, body)
		if err := WriteReply(out, reply, err); err != nil {
			return err
		}
		if err := out.Flush(); err != nil {
			return err
		}
	}
}

type agent struct {
	session uint32
	desk    uintptr
	// attachErr: how the last attach went, for errors.
	attachErr string
	g         grabber
}

func (a *agent) handle(op byte, body []byte) ([]byte, error) {
	switch op {
	case OpHello:
		b := make([]byte, 8)
		binary.LittleEndian.PutUint32(b, Version)
		binary.LittleEndian.PutUint32(b[4:], a.session)
		return b, nil
	case OpState:
		name := a.attach()
		return State{Locked: sessionLocked(a.session), Secure: name != "Default", Desktop: name}.Encode(), nil
	case OpGrab:
		req, err := DecodeGrab(body)
		if err != nil {
			return nil, err
		}
		a.attach()
		px, err := a.g.grab(req)
		if err != nil {
			// The desktop may have switched under the grab: once more.
			a.attach()
			if px, err = a.g.grab(req); err != nil {
				return nil, err
			}
		}
		// Byte 0 ("same") stays 0: several clients share the agent, so only
		// each client can tell what it already has.
		out := make([]byte, 1, 1+len(px))
		return append(out, px...), nil
	case OpInput, OpInputSecure:
		raw, n, err := DecodeInput(body)
		if err != nil {
			return nil, err
		}
		if name := a.attach(); op == OpInputSecure && (name == "" || name == "Default") {
			return nil, ErrNotSecure
		}
		if sendInput(raw, n) == nil {
			return nil, nil
		}
		if name := a.attach(); op == OpInputSecure && (name == "" || name == "Default") {
			return nil, ErrNotSecure
		}
		err = sendInput(raw, n)
		if err == nil {
			return nil, nil
		}
		return nil, fmt.Errorf("SendInput failed on the %s desktop (%s): %v", a.name(), a.attachErr, err)
	}
	return nil, fmt.Errorf("secdesk: unknown op %d", op)
}

func sendInput(raw []byte, n int) error {
	// SendInput wants its INPUTs aligned (ERROR_NOACCESS otherwise), and
	// raw sits at an odd offset of the frame it came in.
	aligned := make([]uint64, (len(raw)+7)/8)
	copy(unsafe.Slice((*byte)(unsafe.Pointer(&aligned[0])), len(raw)), raw)
	r, _, err := pSendInput.Call(uintptr(n), uintptr(unsafe.Pointer(&aligned[0])), InputSize)
	if int(r) == n {
		return nil
	}
	return err
}

// attach puts this thread on the input desktop (Default, Winlogon,
// Screen-saver) and says which it is.
func (a *agent) attach() string {
	const genericAll = 0x10000000
	h, _, err := pOpenInputDesktop.Call(0, 0, genericAll)
	if h == 0 {
		a.attachErr = fmt.Sprintf("OpenInputDesktop: %v", err)
		return a.name()
	}
	if r, _, err := pSetThreadDesktop.Call(h); r == 0 {
		pCloseDesktop.Call(h)
		a.attachErr = fmt.Sprintf("SetThreadDesktop(%s): %v", desktopName(h), err)
		return a.name()
	}
	a.attachErr = "attached"
	if a.desk != 0 {
		pCloseDesktop.Call(a.desk)
	}
	a.desk = h
	return a.name()
}

func (a *agent) name() string {
	if a.desk == 0 {
		return ""
	}
	return desktopName(a.desk)
}

func desktopName(h uintptr) string {
	const uoiName = 2
	var name [64]uint16
	var n uint32
	if r, _, _ := pGetUserObjectInfo.Call(h, uoiName, uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)*2), uintptr(unsafe.Pointer(&n))); r == 0 {
		return ""
	}
	return syscall.UTF16ToString(name[:])
}

// sessionLocked: WTSSessionInfoEx's SessionFlags for session.
func sessionLocked(session uint32) bool {
	if pWTSQuerySessionInfo.Find() != nil {
		return false
	}
	const wtsSessionInfoEx, sessionStateLock = 25, 0
	var buf *byte
	var n uint32
	r, _, _ := pWTSQuerySessionInfo.Call(0, uintptr(session), wtsSessionInfoEx, uintptr(unsafe.Pointer(&buf)), uintptr(unsafe.Pointer(&n)))
	if r == 0 || buf == nil {
		return false
	}
	defer pWTSFreeMemory.Call(uintptr(unsafe.Pointer(buf)))
	if n < 20 {
		return false
	}
	b := unsafe.Slice(buf, 20)
	if binary.LittleEndian.Uint32(b[0:4]) != 1 {
		return false
	}
	return int32(binary.LittleEndian.Uint32(b[16:20])) == sessionStateLock
}

// SessionLocked is sessionLocked for callers in this session.
func SessionLocked() bool {
	var session uint32
	if windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &session) != nil {
		return false
	}
	return sessionLocked(session)
}

type bitmapInfoHeader struct {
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

// grabber keeps a DIB of the last size; the screen DC is taken per grab,
// as the desktop under it may have changed.
type grabber struct {
	mem, dib, old uintptr
	bits          unsafe.Pointer
	w, h          int
}

func (g *grabber) free() {
	if g.mem != 0 {
		pSelectObject.Call(g.mem, g.old)
		pDeleteDC.Call(g.mem)
	}
	if g.dib != 0 {
		pDeleteObject.Call(g.dib)
	}
	*g = grabber{}
}

func (g *grabber) grab(req GrabRequest) ([]byte, error) {
	screen, _, _ := pGetDC.Call(0)
	if screen == 0 {
		return nil, errors.New("no screen to capture")
	}
	defer pReleaseDC.Call(0, screen)
	if g.mem == 0 || g.w != req.W || g.h != req.H {
		g.free()
		mem, _, _ := pCreateCompatibleDC.Call(screen)
		if mem == 0 {
			return nil, errors.New("CreateCompatibleDC failed")
		}
		bi := bitmapInfoHeader{Size: uint32(unsafe.Sizeof(bitmapInfoHeader{})), Width: int32(req.W), Height: -int32(req.H), Planes: 1, BitCount: 32}
		var bits unsafe.Pointer
		dib, _, _ := pCreateDIBSection.Call(screen, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
		if dib == 0 || bits == nil {
			pDeleteDC.Call(mem)
			return nil, errors.New("CreateDIBSection failed")
		}
		old, _, _ := pSelectObject.Call(mem, dib)
		*g = grabber{mem: mem, dib: dib, old: old, bits: bits, w: req.W, h: req.H}
	}
	const halftone, srcCopy = 4, 0x00CC0020
	pSetStretchBltMode.Call(g.mem, halftone)
	pSetBrushOrgEx.Call(g.mem, 0, 0, 0)
	r := req.Rect
	srcW, srcH := r.Right-r.Left, r.Bottom-r.Top
	if ok, _, err := pStretchBlt.Call(g.mem, 0, 0, uintptr(req.W), uintptr(req.H),
		screen, uintptr(r.Left), uintptr(r.Top), uintptr(srcW), uintptr(srcH), srcCopy); ok == 0 {
		return nil, fmt.Errorf("screen capture failed: %v", err)
	}
	if req.Cursor {
		drawCursor(g.mem, r, float64(req.W)/float64(srcW))
	}
	pGdiFlush.Call()
	return unsafe.Slice((*byte)(g.bits), req.W*req.H*4), nil
}

type cursorInfo struct {
	Size   uint32
	Flags  uint32
	Cursor uintptr
	X, Y   int32
}

type iconInfo struct {
	Icon     int32
	XHotspot uint32
	YHotspot uint32
	Mask     uintptr
	Color    uintptr
}

type bitmap struct {
	Type       int32
	Width      int32
	Height     int32
	WidthBytes int32
	Planes     uint16
	BitsPixel  uint16
	Bits       uintptr
}

// drawCursor draws the pointer into the picture, scaled with it.
func drawCursor(dc uintptr, r Rect, scale float64) {
	ci := cursorInfo{Size: uint32(unsafe.Sizeof(cursorInfo{}))}
	if ok, _, _ := pGetCursorInfo.Call(uintptr(unsafe.Pointer(&ci))); ok == 0 || ci.Flags&1 == 0 || ci.Cursor == 0 {
		return
	}
	if ci.X < r.Left || ci.X >= r.Right || ci.Y < r.Top || ci.Y >= r.Bottom {
		return
	}
	var ii iconInfo
	if ok, _, _ := pGetIconInfo.Call(ci.Cursor, uintptr(unsafe.Pointer(&ii))); ok == 0 {
		return
	}
	defer func() {
		if ii.Color != 0 {
			pDeleteObject.Call(ii.Color)
		}
		if ii.Mask != 0 {
			pDeleteObject.Call(ii.Mask)
		}
	}()
	cw, ch := int32(32), int32(32)
	var bm bitmap
	if ii.Color != 0 {
		if ok, _, _ := pGetObjectW.Call(ii.Color, unsafe.Sizeof(bm), uintptr(unsafe.Pointer(&bm))); ok != 0 {
			cw, ch = bm.Width, bm.Height
		}
	} else if ii.Mask != 0 {
		if ok, _, _ := pGetObjectW.Call(ii.Mask, unsafe.Sizeof(bm), uintptr(unsafe.Pointer(&bm))); ok != 0 {
			cw, ch = bm.Width, bm.Height/2
		}
	}
	x := int32(float64(ci.X-r.Left-int32(ii.XHotspot)) * scale)
	y := int32(float64(ci.Y-r.Top-int32(ii.YHotspot)) * scale)
	w := max(1, int32(float64(cw)*scale))
	h := max(1, int32(float64(ch)*scale))
	const diNormal = 3
	pDrawIconEx.Call(dc, uintptr(x), uintptr(y), ci.Cursor, uintptr(w), uintptr(h), 0, 0, diNormal)
}
