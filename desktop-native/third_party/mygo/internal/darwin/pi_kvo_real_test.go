//go:build darwin && pireal

package darwin

// Page input's NSApp filter must leave NSApp's key-value observers alone.
// It used to change NSApp's class with object_setClass, after the app
// delegate and AppKit's remote views had started observing NSApp: KVO's
// subclass was dropped, and an NSRemoteView's removeObserver: in its
// dealloc threw "not registered as an observer", crashing the app
// (Discord: Lifesign).
//
//	go test -tags pireal -run TestPageInputKeepsAppObservers ./internal/darwin

import (
	"os"
	"runtime"
	"strings"
	"testing"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

func init() { runtime.LockOSThread() }

var piMain = make(chan func())

func TestMain(m *testing.M) {
	load()
	registerClasses()
	done := make(chan int, 1)
	go func() { done <- m.Run() }()
	for {
		select {
		case code := <-done:
			os.Exit(code)
		case fn := <-piMain:
			fn()
		}
	}
}

func onPIMain(fn func()) {
	ok := make(chan struct{})
	piMain <- func() { fn(); close(ok) }
	<-ok
}

func TestPageInputKeepsAppObservers(t *testing.T) {
	var getClass func(obj id) id
	var getName func(cls id) string
	var instanceMethod func(cls id, s objc.SEL) uintptr
	purego.RegisterLibFunc(&getClass, libObjC, "object_getClass")
	purego.RegisterLibFunc(&getName, libObjC, "class_getName")
	purego.RegisterLibFunc(&instanceMethod, libObjC, "class_getInstanceMethod")
	classDef("MyGoPIKVOObserver", "NSObject", nil, []objc.MethodDef{
		method("observeValueForKeyPath:ofObject:change:context:", func(self id, _ objc.SEL, keyPath, object, change id, ctx uintptr) {}),
	})

	onPIMain(func() {
		withPool(func() {
			theBackend = &Backend{}
			theBackend.app = send(class(applicationClass), "sharedApplication")
			app := theBackend.app
			key := nsString("effectiveAppearance")
			// As the app delegate (Backend.Init) and an NSRemoteView do.
			early := alloc("MyGoPIKVOObserver")
			send(app, "addObserver:forKeyPath:options:context:", uintptr(early), uintptr(key), 1, 0)
			remote := alloc("MyGoPIKVOObserver")
			send(app, "addObserver:forKeyPath:options:context:", uintptr(remote), uintptr(key), 3, 7)
			before := getName(getClass(app))

			if err := pageInputSetup(); err != nil {
				t.Fatalf("pageInputSetup: %v", err)
			}

			if after := getName(getClass(app)); after != before || !strings.HasPrefix(after, "NSKVONotifying_") {
				t.Fatalf("NSApp's class went from %s to %s", before, after)
			}
			ours := instanceMethod(class(applicationClass), sel("sendEvent:"))
			if ours == 0 || ours == instanceMethod(class("NSApplication"), sel("sendEvent:")) {
				t.Fatal("MyGoApplication has no sendEvent: of its own")
			}
			// These threw before the fix, an uncaught exception that ends
			// the test process.
			send(app, "removeObserver:forKeyPath:context:", uintptr(remote), uintptr(key), 7)
			send(app, "removeObserver:forKeyPath:", uintptr(early), uintptr(key))
		})
	})
}
