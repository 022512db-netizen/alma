//go:build darwin && z3real

package darwin

// Real AppKit test of the file promise drop (surface_drop_promise.go): the
// NSFilePromiseProviders of this process, as screencaptureui's thumbnail
// or Mail's attachment would put them, on a pasteboard of their own, and
// the receiving side writing their files into a temporary folder.
//
// AppKit lets NSFilePromiseReceiver receive only while a drop is being
// performed (+[_NSDragManager _isDropping]), and a real drag needs the
// Post Event permission, which a run over ssh lacks; the test answers
// that check itself while it drops.
//
//	go test -tags z3real -count=1 -run Z3Promise -v ./internal/darwin

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

func init() { runtime.LockOSThread() }

var (
	z3Main         = make(chan func(), 16)
	z3PromiseFiles = map[id][2]string{} // delegate: name, content
	z3Dropping     bool
)

func TestMain(m *testing.M) {
	load()
	var replace func(cls uintptr, sel objc.SEL, imp objc.IMP, types string) objc.IMP
	var meta func(name string) uintptr
	purego.RegisterLibFunc(&replace, libObjC, "class_replaceMethod")
	purego.RegisterLibFunc(&meta, libObjC, "objc_getMetaClass")
	if c := meta("_NSDragManager"); c != 0 {
		replace(c, sel("_isDropping"), objc.NewIMP(func(self id, _ objc.SEL) bool { return z3Dropping }), "c@:")
	}
	app := send(class("NSApplication"), "sharedApplication")
	send(app, "setActivationPolicy:", 1)
	send(app, "finishLaunching")
	done := make(chan int, 1)
	go func() { done <- m.Run() }()
	mode := retain(nsString("kCFRunLoopDefaultMode"))
	past := retain(send(class("NSDate"), "distantPast"))
	for {
		select {
		case code := <-done:
			os.Exit(code)
		case fn := <-z3Main:
			fn()
		default:
			withPool(func() {
				for {
					ev := send(app, "nextEventMatchingMask:untilDate:inMode:dequeue:", ^uintptr(0), uintptr(past), uintptr(mode), 1)
					if ev == 0 {
						break
					}
					send(app, "sendEvent:", uintptr(ev))
				}
			})
			time.Sleep(2 * time.Millisecond)
		}
	}
}

func z3OnMain(fn func()) {
	ch := make(chan struct{})
	z3Main <- func() { fn(); close(ch) }
	<-ch
}

func z3PromiseClass() {
	if hasClass("Z3TestPromiseDelegate") {
		return
	}
	classDef("Z3TestPromiseDelegate", "NSObject", []string{"NSFilePromiseProviderDelegate"}, []objc.MethodDef{
		method("filePromiseProvider:fileNameForType:", func(self id, _ objc.SEL, p, typ id) id {
			return nsString(z3PromiseFiles[self][0])
		}),
		method("filePromiseProvider:writePromiseToURL:completionHandler:", func(self id, _ objc.SEL, p, u id, handler uintptr) {
			err := os.WriteFile(goString(send(u, "path")), []byte(z3PromiseFiles[self][1]), 0o644)
			var nserr id
			if err != nil {
				nserr = send(class("NSError"), "errorWithDomain:code:userInfo:", uintptr(nsString("z3")), 1, 0)
			}
			callBlock(handler, uintptr(nserr))
		}),
	})
}

// z3PromiseItems puts one promise per file (a "" name: a file with a URL,
// no promise) on a new pasteboard and receives them as a drop does. The
// sources do not write (that takes a real drag); end ends the drag as
// AppKit does, which cancels what is left.
func z3PromiseItems(t *testing.T, files [][2]string) (promise []bool, received bool, dir string, got chan map[int][]string, end func()) {
	var pb id
	var recvs []id
	got = make(chan map[int][]string, 1)
	promiseReceived = func(r []id, d string) { recvs, dir = r, d }
	defer func() { promiseReceived = nil }()
	z3OnMain(func() {
		z3PromiseClass()
		withPool(func() {
			pb = retain(send(class("NSPasteboard"), "pasteboardWithUniqueName"))
			send(pb, "clearContents")
			var writers []id
			for _, f := range files {
				if f[0] == "" {
					writers = append(writers, fileURL(f[1]))
					continue
				}
				del := send(send(class("Z3TestPromiseDelegate"), "alloc"), "init")
				z3PromiseFiles[del] = f
				writers = append(writers, autorelease(send(send(class("NSFilePromiseProvider"), "alloc"), "initWithFileType:delegate:", uintptr(nsString("public.png")), uintptr(del))))
			}
			if !sendBool(pb, "writeObjects:", uintptr(nsArray(writers...))) {
				t.Errorf("writeObjects failed")
			}
			for _, item := range arrayItems(send(pb, "pasteboardItems")) {
				var types []string
				for _, ty := range arrayItems(send(item, "types")) {
					types = append(types, goString(ty))
				}
				t.Logf("item types %v", types)
				promise = append(promise, promiseItem(item))
			}
			z3Dropping = true
			defer func() { z3Dropping = false }()
			received = receivePromises(pb, func(fn func()) { z3Main <- fn }, func(f map[int][]string) { got <- f })
		})
	})
	t.Logf("%d receivers", len(recvs))
	end = func() {
		z3OnMain(func() {
			for _, r := range recvs {
				send(r, "draggingEnded:", 0)
			}
			send(pb, "releaseGlobally")
			release(pb)
		})
	}
	return
}

func TestZ3PromiseTypes(t *testing.T) {
	var types map[string]bool
	z3OnMain(func() { types = promiseTypes() })
	t.Logf("readableDraggedTypes %v", types)
	if len(types) == 0 {
		t.Fatal("no promise types")
	}
}

// TestZ3PromiseDrop: promise items are told from file items, every
// promise item gets a receiver writing into a new mygo-drop- folder, and a
// drag that ends with nothing written drops no files rather than hanging.
// (The sources writing needs a real drag: see the file comment.)
func TestZ3PromiseDrop(t *testing.T) {
	plain := filepath.Join(t.TempDir(), "plain.txt")
	os.WriteFile(plain, []byte("x"), 0o644)
	want := [][2]string{{"Screenshot 2026-11-06 at 10.00.00.png", "shot"}, {"", plain}, {"notes.txt", "hello"}}
	promise, received, dir, got, end := z3PromiseItems(t, want)
	if len(promise) != 3 || !promise[0] || promise[1] || !promise[2] {
		t.Fatalf("promise items %v", promise)
	}
	if !received {
		t.Fatal("no receivers")
	}
	if !strings.HasPrefix(filepath.Base(dir), "mygo-drop-") {
		t.Errorf("dir %q", dir)
	}
	defer os.RemoveAll(dir)
	select {
	case f := <-got:
		t.Fatalf("done before the drag ended: %v", f)
	case <-time.After(time.Second):
	}
	end()
	select {
	case f := <-got:
		if len(f) != 0 {
			t.Errorf("files %v", f)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("never done after the drag ended")
	}
}
