//go:build darwin

package app

// The person at the Mac while the phone has its display (Fit to phone).
// That display sits beside the Mac's main one but shows on no screen
// here: the pointer could wander onto it (or be left there by the phone's
// taps) and click into nothing, and an app whose window the phone took
// looked dead from the Dock until the phone let go (Discord: xiaoyumuxi).
// The Mac's own input — an event without the phone's sentinel — keeps the
// pointer off it, and a local click or key that brings an app forward
// brings that app's window back to the Mac.

import (
	"sync"
	"sync/atomic"
	"time"

	"github.com/ebitengine/purego"
	"github.com/egoist/mygo"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

type slvlPoint struct{ X, Y float64 }

const (
	slvlTick = 250 * time.Millisecond
	// slvlSettle: a click on the Dock or a Cmd-Tab brings the app forward
	// a moment after the event.
	slvlSettle = 350 * time.Millisecond

	slvlEvLeftDown     = 1
	slvlEvRightDown    = 3
	slvlEvMoved        = 5
	slvlEvLeftDragged  = 6
	slvlEvRightDragged = 7
	slvlEvOtherDown    = 25
	slvlEvOtherDragged = 27
)

var slvl struct {
	once sync.Once
	err  error
	loc  func(ev uintptr) slvlPoint
	warp func(p slvlPoint) int32
	join func(on bool) int32
	cb   uintptr

	area atomic.Pointer[slpRect]   // the phone's display, global points; nil: none
	last atomic.Pointer[slvlPoint] // the local pointer's last spot off it
	home atomic.Pointer[slvlPoint] // the main display's middle
	poke chan struct{}
	tap  atomic.Uintptr
	mu   sync.Mutex // one watch at a time
}

func slvlLoad() error {
	slvl.once.Do(func() {
		if slvl.err = slpLoad(); slvl.err != nil {
			return
		}
		cg, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			slvl.err = err
			return
		}
		for _, f := range []struct {
			p    any
			name string
		}{{&slvl.loc, "CGEventGetLocation"}, {&slvl.warp, "CGWarpMouseCursorPosition"}, {&slvl.join, "CGAssociateMouseAndMouseCursorPosition"}} {
			p, err := purego.Dlsym(cg, f.name)
			if err != nil {
				slvl.err = err
				return
			}
			purego.RegisterFunc(f.p, p)
		}
		slvl.cb = purego.NewCallback(slvlTapEvent)
		slvl.poke = make(chan struct{}, 1)
	})
	return slvl.err
}

func slvlIn(p slvlPoint, r slpRect) bool {
	return p.X >= r.X && p.X < r.X+r.W && p.Y >= r.Y && p.Y < r.Y+r.H
}

// slvlBack is where the pointer goes off area: its last local spot, else
// the main display's middle.
func slvlBack(area slpRect) (slvlPoint, bool) {
	if p := slvl.last.Load(); p != nil && !slvlIn(*p, area) {
		return *p, true
	}
	if p := slvl.home.Load(); p != nil && !slvlIn(*p, area) {
		return *p, true
	}
	return slvlPoint{}, false
}

func slvlPoke() {
	select {
	case slvl.poke <- struct{}{}:
	default:
	}
}

// slvlTapEvent sees the Mac's input on the main thread (listen only).
func slvlTapEvent(_ uintptr, typ uintptr, ev uintptr, _ uintptr) uintptr {
	n := &slpNative
	t := uint32(typ)
	if t == slpEvTapOffTimeout || t == slpEvTapOffUserInput {
		if p := slvl.tap.Load(); p != 0 {
			n.tapEnable(p, true)
		}
		return ev
	}
	if ev == 0 || n.eventField(ev, slpFieldUserData) == slpSyntheticSentinel {
		return ev // the phone's
	}
	switch t {
	case slvlEvLeftDown, slvlEvRightDown, slvlEvOtherDown, slvlEvMoved, slvlEvLeftDragged, slvlEvRightDragged, slvlEvOtherDragged:
		p := slvl.loc(ev)
		if a := slvl.area.Load(); a != nil && slvlIn(p, *a) {
			if to, ok := slvlBack(*a); ok {
				slvl.warp(to)
				slvl.join(true) // no pause after the warp
			}
		} else {
			slvl.last.Store(&p)
		}
		if t == slvlEvLeftDown || t == slvlEvRightDown || t == slvlEvOtherDown {
			slvlPoke()
		}
	case slpEvKeyDown:
		slvlPoke()
	}
	return ev
}

// slvlOpenTap opens the listen-only tap (main thread); 0 without the
// permission to listen (never asks for it).
func slvlOpenTap() slpTap {
	n := &slpNative
	ok := n.axTrusted()
	if !ok && n.listenOK != nil {
		ok = n.listenOK()
	}
	if !ok {
		return slpTap{}
	}
	const sessionTap, headInsert, listenOnly = 1, 0, 1
	var mask uint64
	for _, t := range []uint{slvlEvLeftDown, slvlEvRightDown, slvlEvMoved, slvlEvLeftDragged, slvlEvRightDragged, slvlEvOtherDown, slvlEvOtherDragged, slpEvKeyDown} {
		mask |= 1 << t
	}
	port := n.tapCreate(sessionTap, headInsert, listenOnly, mask, slvl.cb, 0)
	if port == 0 {
		return slpTap{}
	}
	src := n.portSource(0, port, 0)
	if src == 0 {
		n.portInval(port)
		n.cfRelease(port)
		return slpTap{}
	}
	n.addSource(n.mainLoop(), src, n.commonModes)
	n.tapEnable(port, true)
	slvl.tap.Store(port)
	return slpTap{port, src}
}

func slvlCloseTap(t slpTap) {
	if t.port == 0 {
		return
	}
	n := &slpNative
	slvl.tap.CompareAndSwap(t.port, 0)
	n.tapEnable(t.port, false)
	n.removeSource(n.mainLoop(), t.src, n.commonModes)
	n.portInval(t.port)
	n.cfRelease(t.src)
	n.cfRelease(t.port)
}

// slVDWatchLocal watches the Mac's own input while get answers a display
// standing; the func it answers stops it.
func slVDWatchLocal(get func() (herdr.SlVirtualDisplayInfo, herdr.SlVDWindows, bool)) func() {
	if slvlLoad() != nil {
		return func() {}
	}
	stop := make(chan struct{})
	var once sync.Once
	go slvlRun(get, stop)
	return func() { once.Do(func() { close(stop) }) }
}

func slvlRun(get func() (herdr.SlVirtualDisplayInfo, herdr.SlVDWindows, bool), stop <-chan struct{}) {
	slvl.mu.Lock()
	defer slvl.mu.Unlock()
	select {
	case <-stop:
		return
	default:
	}
	look := func() (herdr.SlVirtualDisplayInfo, herdr.SlVDWindows, bool) {
		info, before, ok := get()
		if !ok {
			slvl.area.Store(nil)
			return info, before, false
		}
		x, y, w, h := herdr.SlVDArea(info)
		slvl.area.Store(&slpRect{X: x, Y: y, W: w, H: h})
		if hx, hy, ok := herdr.SlVDHome(); ok {
			slvl.home.Store(&slvlPoint{hx, hy})
		}
		return info, before, true
	}
	look()
	opened := make(chan slpTap, 1)
	go mygo.RunOnMain(func() { opened <- slvlOpenTap() })
	var tap slpTap
	select {
	case tap = <-opened:
	case <-stop:
		go func() { slvlCloseTapLater(<-opened) }()
		slvl.area.Store(nil)
		return
	}
	defer func() {
		slvl.area.Store(nil)
		slvlCloseTapLater(tap)
	}()
	// A poke from before this watch is stale.
	select {
	case <-slvl.poke:
	default:
	}
	tick := time.NewTicker(slvlTick)
	defer tick.Stop()
	for {
		select {
		case <-stop:
			return
		case <-tick.C:
			look()
		case <-slvl.poke:
			select {
			case <-stop:
				return
			case <-time.After(slvlSettle):
			}
			if info, before, ok := look(); ok {
				herdr.SlVDReclaimFront(info, before)
			}
		}
	}
}

func slvlCloseTapLater(t slpTap) {
	if t.port != 0 {
		go mygo.RunOnMain(func() { slvlCloseTap(t) })
	}
}
