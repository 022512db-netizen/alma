//go:build darwin

package app

// The privacy screen on macOS (sl_privacy.go): one borderless black panel
// over each screen, at the screen-saver level (above the menu bar and the
// Dock).
//
//   - Out of the picture: the phone's picture is ScreenCaptureKit's, the
//     app's own display stream (herdr) and the helper's shot_display.
//     Both leave the panels out by window id (SCContentFilter
//     excludingWindows:): herdr.SlExcludeWindows hands every display
//     stream, running ones included, the panels' ids; the helper finds
//     them by their title (slpTitle). sharingType none is no help here:
//     macOS 15 and later capture such windows anyway. Before the curtain
//     is drawn the panels show only a 16pt pattern of two near-blacks, and
//     herdr's capture, through that same filter, must not find it;
//     otherwise they are taken down and the answer is unsupported.
//   - No input: ignoresMouseEvents, so the phone's clicks reach the
//     windows under it; a non-activating panel that never becomes key or
//     main, out of the window cycle and of the phone's window lists (they
//     list layer 0 only).
//   - Locked: no curtain over the lock screen the phone unlocks from. Not
//     up while the Mac is locked (errSlpLater); one that is up when it
//     locks is taken off the screen and comes back, proven again, once it
//     is unlocked.
//   - Ways out at the computer: holding Esc for 1.5s. A listen-only event
//     tap sees the key; the phone's keys (the helper's, marked with
//     slpSyntheticSentinel) don't count. Without the Input Monitoring or
//     Accessibility permission there is no tap, and the key's state is
//     polled instead, which can't tell the phone's Esc apart. The app
//     quitting takes its panels with it.

import (
	"errors"
	"fmt"
	"math"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

const (
	// slpTitle names the panels; the helper (computer-use Capture.swift)
	// leaves windows of this title out of its captures.
	slpTitle = "Alma Privacy Screen"
	// slpSyntheticSentinel is kCGEventSourceUserData on every event the
	// helper posts (computer-use FocusStealth.swift).
	slpSyntheticSentinel = 0x414C_4D41_4E4F_464C

	slpLevel = 1000 // NSScreenSaverWindowLevel

	slpFadeIn      = 180 * time.Millisecond
	slpFadeOut     = 120 * time.Millisecond
	slpFadeTick    = time.Second / 120 // a step each refresh of a ProMotion display
	slpTick        = 100 * time.Millisecond
	slpEscHold     = 1500 * time.Millisecond
	slpUnlockGrace = 6 * time.Second
	slpUnlockRetry = 500 * time.Millisecond

	// The probe: a 4×4 checkerboard of 4pt cells, slpProbeInset points
	// from the bottom-right corner, read back at one pixel a point.
	slpProbeCells  = 4
	slpProbeCell   = 4
	slpProbeSide   = slpProbeCells * slpProbeCell
	slpProbeInset  = 32
	slpProbeSlack  = 6
	slpProbeSettle = 120 * time.Millisecond

	slpLineGrey = 0x5C
	slpHintGrey = 0x3A

	slpEscKeycode = 53
)

// slpProbeA and slpProbeB are the pattern's two near-blacks (R, G, B).
var (
	slpProbeA = [3]byte{16, 0, 16}
	slpProbeB = [3]byte{0, 16, 0}
)

type slpRect struct{ X, Y, W, H float64 }

// slpProbeColor is the pattern's colour at cell (x, y), from the top-left.
func slpProbeColor(x, y int) [3]byte {
	if (x+y)%2 == 0 {
		return slpProbeA
	}
	return slpProbeB
}

// slpMatchesProbe: is this side×side BGRA picture the probe pattern? Each
// cell is judged by the middle 2×2 of its pixels, so a scaled read that
// blurs the cells' edges still matches.
func slpMatchesProbe(bgra []byte) bool {
	const side = slpProbeSide
	if len(bgra) < side*side*4 {
		return false
	}
	for cy := range slpProbeCells {
		for cx := range slpProbeCells {
			want := slpProbeColor(cx, cy)
			var sum [3]int
			for dy := 1; dy <= 2; dy++ {
				for dx := 1; dx <= 2; dx++ {
					i := ((cy*slpProbeCell+dy)*side + cx*slpProbeCell + dx) * 4
					sum[0] += int(bgra[i+2]) // R
					sum[1] += int(bgra[i+1]) // G
					sum[2] += int(bgra[i])   // B
				}
			}
			for k := range 3 {
				if d := sum[k]/4 - int(want[k]); d < -slpProbeSlack || d > slpProbeSlack {
					return false
				}
			}
		}
	}
	return true
}

// slpEase is the fades' strong ease-out (cubic-bezier(.23, 1, .32, 1),
// near enough).
func slpEase(t float64) float64 {
	t = min(max(t, 0), 1)
	return 1 - math.Pow(1-t, 5)
}

// slpShouldRetryUnlock reports whether a failed curtain restore right after
// unlock should be retried while ScreenCaptureKit brings displays back. A
// probe that actually saw the pattern is never retried.
func slpShouldRetryUnlock(seen, locked bool, elapsed time.Duration) bool {
	if seen {
		return false
	}
	return locked || elapsed < slpUnlockGrace
}

// ---- native calls ----

var slpNative struct {
	once sync.Once
	err  error

	tapCreate     func(tap, place, options uint32, mask uint64, cb, info uintptr) uintptr
	tapEnable     func(tap uintptr, on bool)
	eventField    func(ev uintptr, field uint32) int64
	keyState      func(state int32, key uint16) bool
	listenOK      func() bool // CGPreflightListenEventAccess (10.15+), may be nil
	secInput      func() bool // IsSecureEventInputEnabled (HIToolbox), may be nil
	axTrusted     func() bool
	sessionDict   func() uintptr
	portSource    func(alloc, port uintptr, order int) uintptr
	mainLoop      func() uintptr
	addSource     func(loop, src, mode uintptr)
	removeSource  func(loop, src, mode uintptr)
	portInval     func(port uintptr)
	cfRelease     func(p uintptr)
	cfDictGet     func(d, k uintptr) uintptr
	cfBool        func(b uintptr) bool
	cfStr         func(alloc uintptr, s string, enc uint32) uintptr
	commonModes   uintptr
	kLockedKey    uintptr
	tapCB         uintptr
	sel           func(string) objc.SEL
	nsColor       objc.ID
	sNew, sAlloc  objc.SEL
	sRel, sRetain objc.SEL
}

func slpLoad() error {
	n := &slpNative
	n.once.Do(func() {
		open := func(path string) uintptr {
			if n.err != nil {
				return 0
			}
			h, err := purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_GLOBAL)
			if err != nil {
				n.err = err
			}
			return h
		}
		fw := func(name string) string { return "/System/Library/Frameworks/" + name + ".framework/" + name }
		cg, cf, as := open(fw("CoreGraphics")), open(fw("CoreFoundation")), open(fw("ApplicationServices"))
		open(fw("AppKit"))
		if n.err != nil {
			return
		}
		reg := func(fptr any, lib uintptr, name string) {
			p, err := purego.Dlsym(lib, name)
			if err != nil {
				if n.err == nil {
					n.err = err
				}
				return
			}
			purego.RegisterFunc(fptr, p)
		}
		reg(&n.tapCreate, cg, "CGEventTapCreate")
		reg(&n.tapEnable, cg, "CGEventTapEnable")
		reg(&n.eventField, cg, "CGEventGetIntegerValueField")
		reg(&n.keyState, cg, "CGEventSourceKeyState")
		reg(&n.sessionDict, cg, "CGSessionCopyCurrentDictionary")
		reg(&n.axTrusted, as, "AXIsProcessTrusted")
		reg(&n.portSource, cf, "CFMachPortCreateRunLoopSource")
		reg(&n.mainLoop, cf, "CFRunLoopGetMain")
		reg(&n.addSource, cf, "CFRunLoopAddSource")
		reg(&n.removeSource, cf, "CFRunLoopRemoveSource")
		reg(&n.portInval, cf, "CFMachPortInvalidate")
		reg(&n.cfRelease, cf, "CFRelease")
		reg(&n.cfDictGet, cf, "CFDictionaryGetValue")
		reg(&n.cfBool, cf, "CFBooleanGetValue")
		reg(&n.cfStr, cf, "CFStringCreateWithCString")
		if n.err != nil {
			return
		}
		if p, err := purego.Dlsym(cg, "CGPreflightListenEventAccess"); err == nil && p != 0 {
			purego.RegisterFunc(&n.listenOK, p)
		}
		if hi, err := purego.Dlopen("/System/Library/Frameworks/Carbon.framework/Versions/A/Frameworks/HIToolbox.framework/HIToolbox", purego.RTLD_NOW|purego.RTLD_GLOBAL); err == nil && hi != 0 {
			if p, err := purego.Dlsym(hi, "IsSecureEventInputEnabled"); err == nil && p != 0 {
				purego.RegisterFunc(&n.secInput, p)
			}
		}
		p, err := purego.Dlsym(cf, "kCFRunLoopCommonModes")
		if err != nil || p == 0 {
			n.err = errors.New("no kCFRunLoopCommonModes")
			return
		}
		n.commonModes = **(**uintptr)(unsafe.Pointer(&p))
		n.kLockedKey = n.cfStr(0, "CGSSessionScreenIsLocked", 0x08000100)
		n.tapCB = purego.NewCallback(slpTapEvent)
		n.sel = objc.RegisterName
		n.sNew, n.sAlloc, n.sRel, n.sRetain = n.sel("new"), n.sel("alloc"), n.sel("release"), n.sel("retain")
		n.nsColor = objc.ID(objc.GetClass("NSColor"))
		if objc.GetClass("NSPanel") == 0 {
			n.err = errors.New("no AppKit")
		}
	})
	return n.err
}

// slpLocked: the Mac's screen is locked.
func slpLocked() bool {
	n := &slpNative
	d := n.sessionDict()
	if d == 0 {
		return false
	}
	defer n.cfRelease(d)
	v := n.cfDictGet(d, n.kLockedKey)
	return v != 0 && n.cfBool(v)
}

func slpNSString(s string) objc.ID {
	b := append([]byte(s), 0)
	id := objc.ID(objc.GetClass("NSString")).Send(slpNative.sel("stringWithUTF8String:"), &b[0])
	runtime.KeepAlive(b)
	return id
}

func slpGrey(v byte) objc.ID {
	f := float64(v) / 255
	return slpNative.nsColor.Send(slpNative.sel("colorWithSRGBRed:green:blue:alpha:"), f, f, f, 1.0)
}

// ---- the Esc hold ----

// slpEscDown is when Esc went down at the computer (unix nanoseconds; 0:
// it's up). The tap writes it on the main thread, the curtain reads it.
var slpEscDown atomic.Int64

const (
	slpEvKeyDown         = 10
	slpEvKeyUp           = 11
	slpEvTapOffTimeout   = 0xFFFFFFFE
	slpEvTapOffUserInput = 0xFFFFFFFF
	slpFieldKeycode      = 9
	slpFieldAutorepeat   = 8
	slpFieldUserData     = 42
)

// slpTapNow is the event tap the curtain has open (one at a time).
var slpTapNow atomic.Uintptr

func slpTapEvent(_ uintptr, typ uintptr, ev uintptr, _ uintptr) uintptr {
	n := &slpNative
	switch uint32(typ) {
	case slpEvTapOffTimeout, slpEvTapOffUserInput:
		if t := slpTapNow.Load(); t != 0 {
			n.tapEnable(t, true)
		}
	case slpEvKeyDown, slpEvKeyUp:
		if ev == 0 || n.eventField(ev, slpFieldKeycode) != slpEscKeycode {
			break
		}
		if n.eventField(ev, slpFieldUserData) == slpSyntheticSentinel {
			break // the phone's
		}
		if uint32(typ) == slpEvKeyUp {
			slpEscDown.Store(0)
		} else if n.eventField(ev, slpFieldAutorepeat) == 0 || slpEscDown.Load() == 0 {
			slpEscDown.CompareAndSwap(0, time.Now().UnixNano())
		}
	}
	return ev
}

// slpTap is an open listen-only tap on the main run loop.
type slpTap struct{ port, src uintptr }

// slpOpenTap opens the tap (on the main thread); zero without the
// permission to listen to the keyboard. Never asks for it: a curtain
// should not bring up a system prompt.
func slpOpenTap() slpTap {
	n := &slpNative
	ok := n.axTrusted()
	if !ok && n.listenOK != nil {
		ok = n.listenOK()
	}
	if !ok {
		return slpTap{}
	}
	const sessionTap, headInsert, listenOnly = 1, 0, 1
	mask := uint64(1)<<slpEvKeyDown | uint64(1)<<slpEvKeyUp
	port := n.tapCreate(sessionTap, headInsert, listenOnly, mask, n.tapCB, 0)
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
	slpTapNow.Store(port)
	return slpTap{port, src}
}

func (t slpTap) close() {
	if t.port == 0 {
		return
	}
	n := &slpNative
	slpTapNow.CompareAndSwap(t.port, 0)
	n.tapEnable(t.port, false)
	n.removeSource(n.mainLoop(), t.src, n.commonModes)
	n.portInval(t.port)
	n.cfRelease(t.src)
	n.cfRelease(t.port)
}

// ---- the panels ----

// slpScreen is one screen: its display and frame (Cocoa coordinates).
type slpScreen struct {
	display uint32
	frame   slpRect
}

// slpScreens lists the screens (main thread).
func slpScreens() []slpScreen {
	sel := slpNative.sel
	var out []slpScreen
	arr := objc.ID(objc.GetClass("NSScreen")).Send(sel("screens"))
	n := objc.Send[uint64](arr, sel("count"))
	key := slpNSString("NSScreenNumber")
	for i := uint64(0); i < n; i++ {
		s := arr.Send(sel("objectAtIndex:"), i)
		num := s.Send(sel("deviceDescription")).Send(sel("objectForKey:"), key)
		var id uint32
		if num != 0 {
			id = objc.Send[uint32](num, sel("unsignedIntValue"))
		}
		out = append(out, slpScreen{display: id, frame: objc.Send[slpRect](s, sel("frame"))})
	}
	return out
}

func slpSameScreens(a, b []slpScreen) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// slpPanel is the curtain over one screen.
type slpPanel struct {
	win    objc.ID
	num    uint32
	screen slpScreen
}

// slpNewPanel puts up a panel over s showing only the probe pattern
// (main thread).
func slpNewPanel(s slpScreen) (slpPanel, error) {
	n := &slpNative
	sel := n.sel
	const borderless, nonactivating, buffered = 0, 1 << 7, 2
	p := objc.ID(objc.GetClass("NSPanel")).Send(n.sAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
		s.frame, uint64(borderless|nonactivating), uint64(buffered), false)
	if p == 0 {
		return slpPanel{}, errors.New("no window for the privacy screen")
	}
	p.Send(sel("setReleasedWhenClosed:"), false)
	p.Send(sel("setTitle:"), slpNSString(slpTitle))
	p.Send(sel("setLevel:"), slpLevel)
	// Every Space, full-screen ones too; stays put in Mission Control;
	// out of ⌘` and the window cycle.
	const allSpaces, stationary, ignoresCycle, fullScreenAux = 1 << 0, 1 << 4, 1 << 6, 1 << 8
	p.Send(sel("setCollectionBehavior:"), uint64(allSpaces|stationary|ignoresCycle|fullScreenAux))
	p.Send(sel("setIgnoresMouseEvents:"), true)
	p.Send(sel("setHidesOnDeactivate:"), false)
	p.Send(sel("setBecomesKeyOnlyIfNeeded:"), true)
	p.Send(sel("setCanHide:"), false)
	p.Send(sel("setHasShadow:"), false)
	p.Send(sel("setAnimationBehavior:"), 2) // NSWindowAnimationBehaviorNone
	p.Send(sel("setOpaque:"), false)
	p.Send(sel("setBackgroundColor:"), n.nsColor.Send(sel("clearColor")))
	p.Send(sel("setAlphaValue:"), 1.0)
	// A borderless window is not kept below the menu bar.
	p.Send(sel("setFrame:display:"), s.frame, false)
	content := p.Send(sel("contentView"))
	for cy := range slpProbeCells {
		for cx := range slpProbeCells {
			col := slpProbeColor(cx, cy)
			r := slpRect{
				X: s.frame.W - slpProbeInset + float64(cx*slpProbeCell),
				// Cocoa's y runs up: the pattern's top row is highest.
				Y: slpProbeInset - float64((cy+1)*slpProbeCell),
				W: slpProbeCell, H: slpProbeCell,
			}
			v := objc.ID(objc.GetClass("NSView")).Send(n.sAlloc).Send(sel("initWithFrame:"), r)
			v.Send(sel("setWantsLayer:"), true)
			c := n.nsColor.Send(sel("colorWithSRGBRed:green:blue:alpha:"),
				float64(col[0])/255, float64(col[1])/255, float64(col[2])/255, 1.0)
			v.Send(sel("layer")).Send(sel("setBackgroundColor:"), c.Send(sel("CGColor")))
			content.Send(sel("addSubview:"), v)
			v.Send(n.sRel)
		}
	}
	p.Send(sel("orderFrontRegardless"))
	num := objc.Send[int](p, sel("windowNumber"))
	if num <= 0 {
		p.Send(sel("close"))
		p.Send(n.sRel)
		return slpPanel{}, errors.New("the privacy screen's window has no number")
	}
	return slpPanel{win: p, num: uint32(num), screen: s}, nil
}

// reveal turns a probe-only panel into the curtain at alpha a: black,
// with the two dim lines (main thread).
func (p slpPanel) reveal(t slpText, a float64) {
	n := &slpNative
	sel := n.sel
	p.win.Send(sel("setAlphaValue:"), a)
	content := p.win.Send(sel("contentView"))
	for _, v := range slArrayIDs(content.Send(sel("subviews"))) {
		v.Send(sel("removeFromSuperview"))
	}
	p.win.Send(sel("setBackgroundColor:"), n.nsColor.Send(sel("blackColor")))
	p.win.Send(sel("setOpaque:"), true)
	mid := p.screen.frame.H / 2
	for _, l := range []struct {
		text string
		size float64
		grey byte
		up   bool
	}{{t.Line, 15, slpLineGrey, true}, {t.Hint, 12, slpHintGrey, false}} {
		if l.text == "" {
			continue
		}
		f := objc.ID(objc.GetClass("NSTextField")).Send(sel("labelWithString:"), slpNSString(l.text))
		if f == 0 {
			continue
		}
		f.Send(sel("setFont:"), objc.ID(objc.GetClass("NSFont")).Send(sel("systemFontOfSize:"), l.size))
		f.Send(sel("setTextColor:"), slpGrey(l.grey))
		f.Send(sel("sizeToFit"))
		r := objc.Send[slpRect](f, sel("frame"))
		r.X = math.Round((p.screen.frame.W - r.W) / 2)
		if l.up {
			r.Y = math.Round(mid + 2)
		} else {
			r.Y = math.Round(mid - 6 - r.H)
		}
		f.Send(sel("setFrame:"), r)
		content.Send(sel("addSubview:"), f)
	}
	p.win.Send(sel("orderFrontRegardless"))
}

func (p slpPanel) close() {
	if p.win == 0 {
		return
	}
	p.win.Send(slpNative.sel("orderOut:"), 0)
	p.win.Send(slpNative.sel("close"))
	p.win.Send(slpNative.sRel)
}

func slArrayIDs(a objc.ID) []objc.ID {
	if a == 0 {
		return nil
	}
	n := objc.Send[uint64](a, slpNative.sel("count"))
	out := make([]objc.ID, 0, n)
	for i := uint64(0); i < n; i++ {
		out = append(out, a.Send(slpNative.sel("objectAtIndex:"), i))
	}
	return out
}

// ---- the curtain ----

// slpMac is one curtain.
type slpMac struct {
	text      slpText
	dismissed func()
	// exclude: the panels are kept out of the captures (false: the live
	// test's control).
	exclude bool

	mu     sync.Mutex
	panels []slpPanel
	alpha  float64
	hidden bool // taken off the screen while the Mac is locked

	tap        slpTap
	polled     time.Time // Esc's state, polled where there is no tap or Secure Event Input is on
	wasPolling bool
	unlockAt   time.Time // when slpLocked() flipped false while hidden
	retryAt    time.Time // earliest next c.show() attempt after a transient unlock failure
	quit       chan struct{}
	done       chan struct{}
	once       sync.Once
	lifted     bool
	seen       bool // the probe found the pattern (the live test's control)
}

// slpLiveMu: one curtain at a time.
var slpLiveMu sync.Mutex

// slpShow puts the curtain up, once it is proven out of the capture.
func slpShow(t slpText, dismissed func()) (slpCurtain, error) {
	return slpShowWith(t, dismissed, true)
}

func slpShowWith(t slpText, dismissed func(), exclude bool) (*slpMac, error) {
	if err := slpLoad(); err != nil {
		return nil, fmt.Errorf("the privacy screen can't be made here: %w", err)
	}
	if slpLocked() {
		return nil, errSlpLater
	}
	slpLiveMu.Lock()
	c := &slpMac{text: t, dismissed: dismissed, exclude: exclude,
		quit: make(chan struct{}), done: make(chan struct{})}
	panels, err := c.build(nil)
	if err != nil {
		slpLiveMu.Unlock()
		if !c.seen && slpLocked() {
			return nil, errSlpLater
		}
		return nil, err
	}
	slpEscDown.Store(0)
	mygo.RunOnMain(func() {
		for _, p := range panels {
			p.reveal(t, 0)
		}
		c.tap = slpOpenTap()
	})
	c.mu.Lock()
	c.panels = panels
	c.mu.Unlock()
	go c.run()
	return c, nil
}

// build puts up probe-only panels over every screen, keeps them (and
// keep, panels about to go) out of the captures and proves the capture
// doesn't see them; on an error none are left.
func (c *slpMac) build(keep []slpPanel) ([]slpPanel, error) {
	var panels []slpPanel
	var err error
	mygo.RunOnMain(func() {
		screens := slpScreens()
		if len(screens) == 0 {
			err = errors.New("no screen to cover")
			return
		}
		for _, s := range screens {
			p, e := slpNewPanel(s)
			if e != nil {
				err = e
				return
			}
			panels = append(panels, p)
		}
	})
	fail := func(e error) ([]slpPanel, error) {
		mygo.RunOnMain(func() {
			for _, p := range panels {
				p.close()
			}
		})
		if c.exclude {
			_ = herdr.SlExcludeWindows(slpIDs(keep))
		}
		return nil, e
	}
	if err != nil {
		return fail(err)
	}
	if c.exclude {
		if err := herdr.SlExcludeWindows(slpIDs(append(append([]slpPanel(nil), keep...), panels...))); err != nil {
			return fail(fmt.Errorf("can't keep the privacy screen out of screen captures: %w", err))
		}
	}
	// The panels show only the probe pattern: a capture that finds it
	// would find the curtain too.
	c.seen = false
	time.Sleep(slpProbeSettle)
	for _, p := range panels {
		if p.screen.display == 0 {
			continue
		}
		f := p.screen.frame
		if f.W < slpProbeInset || f.H < slpProbeInset {
			continue
		}
		px, err := herdr.SlProbeDisplay(p.screen.display, f.W-slpProbeInset, f.H-slpProbeInset, slpProbeSide, slpProbeSide, slpProbeSide, slpProbeSide)
		if err != nil {
			return fail(fmt.Errorf("the screen can't be read to check the privacy screen: %w", err))
		}
		if slpMatchesProbe(px) {
			c.seen = true
			if c.exclude {
				return fail(errors.New("screen captures on this computer would show the privacy screen"))
			}
		}
	}
	return panels, nil
}

func slpIDs(ps []slpPanel) []uint32 {
	out := make([]uint32, 0, len(ps))
	for _, p := range ps {
		out = append(out, p.num)
	}
	return out
}

func (c *slpMac) Windows() []uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]uint64, 0, len(c.panels))
	for _, p := range c.panels {
		out = append(out, uint64(p.num))
	}
	return out
}

// Close takes the curtain down (a short fade) and waits for it.
func (c *slpMac) Close() {
	c.once.Do(func() { close(c.quit) })
	select {
	case <-c.done:
	case <-time.After(3 * time.Second):
	}
}

// run fades the curtain in and minds it: the Esc hold, the lock, staying
// on top, screens coming and going.
func (c *slpMac) run() {
	defer slpLiveMu.Unlock()
	defer close(c.done)
	c.fade(1, slpFadeIn)
	tick := time.NewTicker(slpTick)
	defer tick.Stop()
	for n := 1; ; n++ {
		select {
		case <-c.quit:
			c.down()
			return
		case <-tick.C:
		}
		if c.escHeld() {
			c.lifted = true
			c.down()
			if c.dismissed != nil {
				go c.dismissed()
			}
			return
		}
		locked := slpLocked()
		switch {
		case locked && !c.hidden:
			c.hide()
			continue
		case locked:
			c.unlockAt = time.Time{}
			c.retryAt = time.Time{}
			continue
		case c.hidden:
			now := time.Now()
			if c.unlockAt.IsZero() {
				c.unlockAt = now
			}
			if !c.retryAt.IsZero() && now.Before(c.retryAt) {
				continue
			}
			if err := c.show(); err != nil {
				if slpLocked() {
					c.unlockAt = time.Time{}
					c.retryAt = time.Time{}
					continue
				}
				if slpShouldRetryUnlock(c.seen, false, time.Since(c.unlockAt)) {
					c.retryAt = time.Now().Add(slpUnlockRetry)
					continue
				}
				c.lifted = true
				c.down()
				if c.dismissed != nil {
					go c.dismissed()
				}
				return
			}
			c.unlockAt = time.Time{}
			c.retryAt = time.Time{}
			continue
		}
		if n%5 == 0 {
			if err := c.mind(); err != nil {
				if !c.seen && slpLocked() {
					c.hide()
					continue
				}
				// Can't be kept out of the picture any more: lifted.
				c.lifted = true
				c.down()
				if c.dismissed != nil {
					go c.dismissed()
				}
				return
			}
		}
	}
}

// escHeld: Esc has been held at the computer for slpEscHold.
func (c *slpMac) escHeld() bool {
	polling := c.tap.port == 0 || (slpNative.secInput != nil && slpNative.secInput())
	if polling {
		// No tap, or Secure Event Input hides keys from listen-only taps:
		// poll the key's state so someone at the Mac can still lift the
		// curtain (the phone's Esc included).
		c.wasPolling = true
		if slpNative.keyState(1, slpEscKeycode) { // kCGEventSourceStateHIDSystemState
			if c.polled.IsZero() {
				c.polled = time.Now()
			}
			slpEscDown.CompareAndSwap(0, c.polled.UnixNano())
		} else {
			c.polled = time.Time{}
			slpEscDown.Store(0)
		}
	} else if c.wasPolling {
		c.wasPolling = false
		if !c.polled.IsZero() && !slpNative.keyState(1, slpEscKeycode) {
			slpEscDown.CompareAndSwap(c.polled.UnixNano(), 0)
		}
		c.polled = time.Time{}
	}
	at := slpEscDown.Load()
	return at != 0 && time.Since(time.Unix(0, at)) >= slpEscHold
}

// mind keeps the panels on top, and over every screen.
func (c *slpMac) mind() error {
	var screens []slpScreen
	mygo.RunOnMain(func() { screens = slpScreens() })
	c.mu.Lock()
	old := c.panels
	c.mu.Unlock()
	cur := make([]slpScreen, 0, len(old))
	for _, p := range old {
		cur = append(cur, p.screen)
	}
	if slpSameScreens(screens, cur) {
		mygo.RunOnMain(func() {
			for _, p := range old {
				p.win.Send(slpNative.sel("orderFrontRegardless"))
			}
		})
		return nil
	}
	// New panels, proven out of the picture while the old ones are
	// still kept out of it, then the old ones go.
	panels, err := c.build(old)
	if err != nil {
		return err
	}
	mygo.RunOnMain(func() {
		for _, p := range panels {
			p.reveal(c.text, c.alpha)
		}
		for _, p := range old {
			p.close()
		}
	})
	c.mu.Lock()
	c.panels = panels
	c.mu.Unlock()
	if c.exclude {
		_ = herdr.SlExcludeWindows(slpIDs(panels))
	}
	return nil
}

// hide takes the panels off the screen while the Mac is locked: the
// phone unlocks it from a picture of the lock screen.
func (c *slpMac) hide() {
	c.mu.Lock()
	old := c.panels
	c.panels = nil
	c.mu.Unlock()
	mygo.RunOnMain(func() {
		for _, p := range old {
			p.close()
		}
	})
	if c.exclude {
		_ = herdr.SlExcludeWindows(nil)
	}
	c.hidden = true
	c.alpha = 0
	c.unlockAt = time.Time{}
	c.retryAt = time.Time{}
}

// show puts the curtain back once the Mac is unlocked, proven again.
func (c *slpMac) show() error {
	panels, err := c.build(nil)
	if err != nil {
		return err
	}
	mygo.RunOnMain(func() {
		for _, p := range panels {
			p.reveal(c.text, 0)
		}
	})
	c.mu.Lock()
	c.panels = panels
	c.mu.Unlock()
	c.hidden = false
	c.fade(1, slpFadeIn)
	return nil
}

// fade moves the panels' alpha to `to` over d.
func (c *slpMac) fade(to float64, d time.Duration) {
	from := c.alpha
	start := time.Now()
	for {
		t := float64(time.Since(start)) / float64(d)
		a := from + (to-from)*slpEase(t)
		if t >= 1 {
			a = to
		}
		c.setAlpha(a)
		if t >= 1 {
			return
		}
		time.Sleep(slpFadeTick)
	}
}

func (c *slpMac) setAlpha(a float64) {
	c.alpha = a
	c.mu.Lock()
	ps := c.panels
	c.mu.Unlock()
	mygo.RunOnMain(func() {
		for _, p := range ps {
			p.win.Send(slpNative.sel("setAlphaValue:"), a)
		}
	})
}

// down fades the curtain out and takes it away for good.
func (c *slpMac) down() {
	if !c.hidden {
		c.fade(0, slpFadeOut)
	}
	c.mu.Lock()
	ps := c.panels
	c.panels = nil
	c.mu.Unlock()
	mygo.RunOnMain(func() {
		for _, p := range ps {
			p.close()
		}
		c.tap.close()
		c.tap = slpTap{}
	})
	slpEscDown.Store(0)
	if c.exclude {
		_ = herdr.SlExcludeWindows(nil)
	}
}
