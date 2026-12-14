//go:build windows

package recorder

import (
	"os"
	"runtime"
	"syscall"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestFrontmostWindowNative(t *testing.T) {
	name, title, ok, err := frontmostWindowNative()
	if !ok || err != nil {
		t.Fatalf("native probe: %q %q %v %v", name, title, ok, err)
	}
	t.Logf("front app: %q title: %q", name, title) // "" over ssh: no desktop, no foreground window
	if got := processSnapshotName(uint32(os.Getpid())); got == "" {
		t.Fatal("this process is not in the process list")
	}
	if got := processImageName(uint32(os.Getpid())); got == "" {
		t.Fatal("this process's image name is unreadable")
	}
	if trimExe("Code.EXE") != "Code" || trimExe("a.b") != "a.b" {
		t.Fatal("trimExe")
	}
	if got := windowText(0); got != "" {
		t.Fatalf("windowText(0) = %q, want empty", got)
	}
}

func TestWindowTextRealWindow(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	procCreateWindowExW := user32.NewProc("CreateWindowExW")
	procDestroyWindow := user32.NewProc("DestroyWindow")

	className, err := syscall.UTF16PtrFromString("STATIC")
	if err != nil {
		t.Fatal(err)
	}
	wantTitle := "Alma Test Window — 活动记录器 2026"
	rawTitle, err := syscall.UTF16PtrFromString("  " + wantTitle + "  ")
	if err != nil {
		t.Fatal(err)
	}
	hwnd, _, callErr := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(rawTitle)),
		0,
		0, 0, 100, 100,
		0, 0, 0, 0,
	)
	if hwnd == 0 {
		t.Fatalf("CreateWindowExW failed: %v", callErr)
	}
	defer procDestroyWindow.Call(hwnd)

	got := windowText(windows.HWND(hwnd))
	if got != wantTitle {
		t.Fatalf("windowText = %q, want %q", got, wantTitle)
	}
}
