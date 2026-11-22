//go:build linux && (amd64 || arm64)

package linux

import (
	"runtime"
	"testing"
)

// alma-releases#548: the app asked WebViewAvailable from a request
// goroutine before any web view was made. Loading WebKitGTK there also set
// the default context's cookie store, which made WebKit on that thread;
// the next WebKit call from the main thread aborted the app.
func TestWebKitOffMainThreadMakesNoWebKitObjects(t *testing.T) {
	calls := 0
	defer func(f func(), b *Backend) { persistDefaultCookies, theBackend = f, b }(persistDefaultCookies, theBackend)
	persistDefaultCookies = func() { calls++ }
	theBackend = &Backend{}

	type result struct {
		main bool
		err  error
	}
	ch := make(chan result)
	var offMain func(tries int)
	offMain = func(tries int) {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		if theBackend.IsMainThread() && tries > 0 {
			// Hold the main thread here so the next goroutine gets another.
			done := make(chan struct{})
			go func() { offMain(tries - 1); close(done) }()
			<-done
			return
		}
		main := theBackend.IsMainThread()
		var err error
		if !main {
			err = webKit()
		}
		ch <- result{main, err}
	}
	go offMain(3)
	r := <-ch
	if r.main {
		t.Skip("no goroutine ran off the main thread")
	}
	if r.err != nil {
		t.Skipf("no WebKitGTK here: %v", r.err)
	}
	if calls != 0 {
		t.Fatalf("webKit() off the main thread set the default context's cookie store (%d calls); WebKit must be made on the main thread", calls)
	}
}
