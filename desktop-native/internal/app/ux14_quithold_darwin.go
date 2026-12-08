//go:build darwin

package app

import (
	"sync"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// The keys of a Cmd+Q being held, read from the session's key state rather
// than from key repeats: with Key Repeat off, or a long Delay Until Repeat,
// no repeat comes, and holding ⌘Q never quit (X: @gpt666666).

var qhCG struct {
	once     sync.Once
	keyState func(state int32, key uint16) bool
	flags    func(state int32) uint64
}

const (
	qhCombinedSessionState = 0       // kCGEventSourceStateCombinedSessionState
	qhCmdFlag              = 1 << 20 // kCGEventFlagMaskCommand
	qhKeyQ                 = 0x0C    // kVK_ANSI_Q, when the event has none
)

func qhLoadCG() bool {
	qhCG.once.Do(func() {
		h, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil || h == 0 {
			return
		}
		ks, err1 := purego.Dlsym(h, "CGEventSourceKeyState")
		fs, err2 := purego.Dlsym(h, "CGEventSourceFlagsState")
		if err1 != nil || err2 != nil || ks == 0 || fs == 0 {
			return
		}
		purego.RegisterFunc(&qhCG.keyState, ks)
		purego.RegisterFunc(&qhCG.flags, fs)
	})
	return qhCG.keyState != nil && qhCG.flags != nil
}

// qhPressedKey is the key code of the key-down that asked to quit (the
// app's current event, on the main thread), so a layout whose ⌘Q is not
// the ANSI Q position is read right.
func qhPressedKey() uint16 {
	ev := objc.ID(objc.GetClass("NSApplication")).Send(objc.RegisterName("sharedApplication")).Send(objc.RegisterName("currentEvent"))
	if ev == 0 || objc.Send[uint64](ev, objc.RegisterName("type")) != 10 /* NSEventTypeKeyDown */ {
		return qhKeyQ
	}
	return objc.Send[uint16](ev, objc.RegisterName("keyCode"))
}

// qhHeld reports whether Cmd and the key are both still down.
func qhHeld(key uint16) bool {
	if !qhLoadCG() {
		return false
	}
	return qhCG.keyState(qhCombinedSessionState, key) && qhCG.flags(qhCombinedSessionState)&qhCmdFlag != 0
}
