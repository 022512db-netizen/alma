//go:build darwin

package app

import (
	"sync"
	"sync/atomic"
	"time"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// Network.framework's path monitor: its handler gets every change of the
// current path, the first one right after it starts.
var (
	nm1Once  sync.Once
	nm1Known = make(chan struct{})
	nm1Flag  atomic.Bool
)

func nm1MeteredNow() bool {
	nm1Once.Do(nm1Start)
	select {
	case <-nm1Known:
	case <-time.After(2 * time.Second):
		return false // no answer: as if unmetered, as before
	}
	return nm1Flag.Load()
}

func nm1Start() {
	const rt = purego.RTLD_GLOBAL | purego.RTLD_NOW
	nw, err := purego.Dlopen("/System/Library/Frameworks/Network.framework/Network", rt)
	if err != nil {
		return
	}
	sys, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", rt)
	if err != nil {
		return
	}
	var (
		create      func() uintptr
		setQueue    func(m, q uintptr)
		setHandler  func(m uintptr, b objc.Block)
		start       func(m uintptr)
		expensive   func(p uintptr) bool
		constrained func(p uintptr) bool
		globalQueue func(id int, flags uint) uintptr
	)
	purego.RegisterLibFunc(&create, nw, "nw_path_monitor_create")
	purego.RegisterLibFunc(&setQueue, nw, "nw_path_monitor_set_queue")
	purego.RegisterLibFunc(&setHandler, nw, "nw_path_monitor_set_update_handler")
	purego.RegisterLibFunc(&start, nw, "nw_path_monitor_start")
	purego.RegisterLibFunc(&expensive, nw, "nw_path_is_expensive")
	purego.RegisterLibFunc(&constrained, nw, "nw_path_is_constrained")
	purego.RegisterLibFunc(&globalQueue, sys, "dispatch_get_global_queue")
	m := create()
	if m == 0 {
		return
	}
	var first sync.Once
	// The monitor and its block live as long as the app.
	handler := objc.NewBlock(func(_ objc.Block, path uintptr) {
		nm1Flag.Store(path != 0 && (expensive(path) || constrained(path)))
		first.Do(func() { close(nm1Known) })
	})
	setQueue(m, globalQueue(0x09, 0)) // QOS_CLASS_UTILITY
	setHandler(m, handler)
	start(m)
}
