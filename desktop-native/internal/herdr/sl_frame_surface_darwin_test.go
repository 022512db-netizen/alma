//go:build darwin

package herdr

import (
	"testing"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// TestSlFrameHoldsSurfaceInUse: a captured frame keeps its IOSurface's use
// count up while anything holds it, and lets go with the last Release.
// ScreenCaptureKit reuses a pool surface by that count, not the buffer's
// retain count: the last frame of a still screen, encoded again seconds
// later, came out black on the phone (Discord: Been).
func TestSlFrameHoldsSurfaceInUse(t *testing.T) {
	if err := slLoadSCK(); err != nil {
		t.Skipf("ScreenCaptureKit unavailable: %v", err)
	}
	if slSCK.pbSurface == nil {
		t.Fatal("IOSurface use-count functions not loaded")
	}
	cv, err := purego.Dlopen("/System/Library/Frameworks/CoreVideo.framework/CoreVideo", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		t.Fatal(err)
	}
	ios, err := purego.Dlopen("/System/Library/Frameworks/IOSurface.framework/IOSurface", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		t.Fatal(err)
	}
	var create func(alloc uintptr, w, h uintptr, fmt uint32, attrs uintptr, out *uintptr) int32
	var useCount func(surf uintptr) int32
	purego.RegisterLibFunc(&create, cv, "CVPixelBufferCreate")
	purego.RegisterLibFunc(&useCount, ios, "IOSurfaceGetUseCount")
	keyPtr, err := purego.Dlsym(cv, "kCVPixelBufferIOSurfacePropertiesKey")
	if err != nil {
		t.Fatal(err)
	}
	key := **(**uintptr)(unsafe.Pointer(&keyPtr))
	var pb uintptr
	slPool(func() {
		dict := objc.ID(objc.GetClass("NSDictionary"))
		attrs := dict.Send(objc.RegisterName("dictionaryWithObject:forKey:"), dict.Send(objc.RegisterName("dictionary")), key)
		if st := create(0, 64, 64, slPix420v, uintptr(attrs), &pb); st != 0 || pb == 0 {
			t.Errorf("CVPixelBufferCreate: %d", st)
		}
	})
	if pb == 0 {
		return
	}
	defer slSCK.pbRelease(pb)
	surf := slSCK.pbSurface(pb)
	if surf == 0 {
		t.Fatal("no IOSurface behind the buffer")
	}
	base := useCount(surf)
	slSCK.pbRetain(pb)
	f := slNewFrame(pb)
	if got := useCount(surf); got != base+1 {
		t.Fatalf("held frame: use count %d, want %d", got, base+1)
	}
	f.Retain() // the sender keeps it as the latest
	f.Release()
	if got := useCount(surf); got != base+1 {
		t.Fatalf("still held: use count %d, want %d", got, base+1)
	}
	f.Release()
	if got := useCount(surf); got != base {
		t.Fatalf("released: use count %d, want %d", got, base)
	}
}
