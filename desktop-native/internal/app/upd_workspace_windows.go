//go:build windows

package app

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"sync"
	"syscall"
	"unsafe"
)

// Windows Virtual Desktop capture & restore via documented Win32 COM
// IVirtualDesktopManager (pure Go syscall.SyscallN, no cgo).

const (
	updWinCOINITApartmentThreaded = 0x2
	updWinRPCEChangedMode         = 0x80010106
	updWinCLSCTXAll               = 0x17

	updWinGWOwner     = 4
	updWinGWLStyle    = -16
	updWinGWLExStyle  = -20
	updWinWSCaption   = 0x00C00000
	updWinWSExToolWin = 0x00000080
)

var (
	// CLSID_VirtualDesktopManager = {aa509086-5ca9-4c25-8f95-589d3c07b48a}
	updWinCLSIDVirtualDesktopManager = updWinGUID{
		D1: 0xaa509086, D2: 0x5ca9, D3: 0x4c25,
		D4: [8]byte{0x8f, 0x95, 0x58, 0x9d, 0x3c, 0x07, 0xb4, 0x8a},
	}
	// IID_IVirtualDesktopManager = {a5cd92ff-29be-454c-8d04-d82879fb3f1b}
	updWinIIDVirtualDesktopManager = updWinGUID{
		D1: 0xa5cd92ff, D2: 0x29be, D3: 0x454c,
		D4: [8]byte{0x8d, 0x04, 0xd8, 0x28, 0x79, 0xfb, 0x3f, 0x1b},
	}

	updWinOle32            = syscall.NewLazyDLL("ole32.dll")
	updWinCoInitializeEx   = updWinOle32.NewProc("CoInitializeEx")
	updWinCoUninitialize   = updWinOle32.NewProc("CoUninitialize")
	updWinCoCreateInstance = updWinOle32.NewProc("CoCreateInstance")

	updWinUser32             = syscall.NewLazyDLL("user32.dll")
	updWinEnumWindows        = updWinUser32.NewProc("EnumWindows")
	updWinIsWindow           = updWinUser32.NewProc("IsWindow")
	updWinIsWindowVisible    = updWinUser32.NewProc("IsWindowVisible")
	updWinGetWindow          = updWinUser32.NewProc("GetWindow")
	updWinGetWindowLongPtrW  = updWinUser32.NewProc("GetWindowLongPtrW")
	updWinGetWindowThreadPID = updWinUser32.NewProc("GetWindowThreadProcessId")

	updWinEnumOnce     sync.Once
	updWinEnumCallback uintptr
	updWinEnumMu       sync.Mutex
	updWinEnumSink     func(uintptr)
)

func updWinPtr(p uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&p)) }

func updWinIdx(i int) uintptr { return uintptr(i) }

// updWinCOMCall invokes vtable slot i on COM object obj.
//
//go:uintptrescapes
func updWinCOMCall(obj uintptr, i int, args ...uintptr) uintptr {
	vtbl := *(*uintptr)(updWinPtr(obj))
	fn := *(*uintptr)(unsafe.Add(updWinPtr(vtbl), uintptr(i)*unsafe.Sizeof(uintptr(0))))
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{obj}, args...)...)
	return r
}

func updWinCOMRelease(obj uintptr) {
	if obj != 0 {
		updWinCOMCall(obj, 2) // IUnknown::Release
	}
}

// updWinWithVDM locks the current goroutine to an OS thread, initializes a COM
// apartment, creates IVirtualDesktopManager, and passes it to fn.
func updWinWithVDM(fn func(vdm uintptr)) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hr, _, _ := updWinCoInitializeEx.Call(0, updWinCOINITApartmentThreaded)
	if int32(hr) >= 0 {
		defer updWinCoUninitialize.Call()
	} else if uint32(hr) != updWinRPCEChangedMode {
		return
	}

	var vdm uintptr
	r, _, _ := updWinCoCreateInstance.Call(
		uintptr(unsafe.Pointer(&updWinCLSIDVirtualDesktopManager)),
		0,
		updWinCLSCTXAll,
		uintptr(unsafe.Pointer(&updWinIIDVirtualDesktopManager)),
		uintptr(unsafe.Pointer(&vdm)),
	)
	if int32(r) < 0 || vdm == 0 {
		return
	}
	defer updWinCOMRelease(vdm)
	fn(vdm)
}

func updWinVDMGetDesktopID(vdm, hwnd uintptr) (updWinGUID, bool) {
	var guid updWinGUID
	// IVirtualDesktopManager::GetWindowDesktopId (vtable slot 4)
	r := updWinCOMCall(vdm, 4, hwnd, uintptr(unsafe.Pointer(&guid)))
	runtime.KeepAlive(&guid)
	if int32(r) < 0 || guid.IsZero() {
		return updWinGUID{}, false
	}
	return guid, true
}

func updWinVDMMoveToDesktop(vdm, hwnd uintptr, id updWinGUID) error {
	// IVirtualDesktopManager::MoveWindowToDesktop (vtable slot 5)
	r := updWinCOMCall(vdm, 5, hwnd, uintptr(unsafe.Pointer(&id)))
	runtime.KeepAlive(&id)
	if int32(r) < 0 {
		return fmt.Errorf("MoveWindowToDesktop failed: HRESULT 0x%08x", uint32(r))
	}
	return nil
}

func updWinWindowPID(hwnd uintptr) uint32 {
	var pid uint32
	updWinGetWindowThreadPID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	return pid
}

func updWinEnumTopWindows() []uintptr {
	updWinEnumOnce.Do(func() {
		updWinEnumCallback = syscall.NewCallback(func(h, _ uintptr) uintptr {
			if updWinEnumSink != nil {
				updWinEnumSink(h)
			}
			return 1
		})
	})
	updWinEnumMu.Lock()
	defer updWinEnumMu.Unlock()
	var list []uintptr
	updWinEnumSink = func(h uintptr) { list = append(list, h) }
	updWinEnumWindows.Call(updWinEnumCallback, 0)
	updWinEnumSink = nil
	return list
}

func updWinFindMainHWND(hint uintptr, requireVisible bool) uintptr {
	selfPID := uint32(os.Getpid())
	if hint != 0 {
		if ok, _, _ := updWinIsWindow.Call(hint); ok != 0 && updWinWindowPID(hint) == selfPID {
			vis, _, _ := updWinIsWindowVisible.Call(hint)
			if !requireVisible || vis != 0 {
				return hint
			}
		}
	}

	var captionedFallback uintptr
	var anyFallback uintptr
	for _, h := range updWinEnumTopWindows() {
		if updWinWindowPID(h) != selfPID {
			continue
		}
		if owner, _, _ := updWinGetWindow.Call(h, updWinGWOwner); owner != 0 {
			continue
		}
		exStyle, _, _ := updWinGetWindowLongPtrW.Call(h, updWinIdx(updWinGWLExStyle))
		if exStyle&updWinWSExToolWin != 0 {
			continue
		}
		vis, _, _ := updWinIsWindowVisible.Call(h)
		if vis != 0 {
			return h
		}
		if requireVisible {
			continue
		}
		if captionedFallback == 0 {
			style, _, _ := updWinGetWindowLongPtrW.Call(h, updWinIdx(updWinGWLStyle))
			if style&updWinWSCaption != 0 {
				captionedFallback = h
			}
		}
		if anyFallback == 0 {
			anyFallback = h
		}
	}
	if captionedFallback != 0 {
		return captionedFallback
	}
	return anyFallback
}

func updWinOpsForVDM(vdm uintptr) updWinVDesktopOps {
	return updWinVDesktopOps{
		FindMainHWND: updWinFindMainHWND,
		GetDesktopID: func(hwnd uintptr) (updWinGUID, bool) {
			return updWinVDMGetDesktopID(vdm, hwnd)
		},
		MoveToDesktop: func(hwnd uintptr, id updWinGUID) error {
			return updWinVDMMoveToDesktop(vdm, hwnd, id)
		},
		PollInterval: updOSWorkspacePollInterval,
	}
}

func updOSWorkspaceSupportsPlatform(backend string) bool { return backend == "windows" }

func updCaptureOSWorkspacePlatform(_ context.Context, winHandle uintptr) *updOSWorkspace {
	var out *updOSWorkspace
	updWinWithVDM(func(vdm uintptr) {
		out = updWinCaptureWith(updWinOpsForVDM(vdm), winHandle)
	})
	return out
}

func updRestoreOSWorkspacePlatform(ctx context.Context, target *updOSWorkspace, winHandle uintptr) bool {
	ok := false
	updWinWithVDM(func(vdm uintptr) {
		ok = updWinRestoreWith(ctx, updWinOpsForVDM(vdm), target, winHandle)
	})
	return ok
}
