//go:build darwin

package app

// The macOS haptic engine: haptictool/src/main.swift in process.
// generic/alignment/level go through NSHapticFeedbackManager's default
// performer; weak/medium/strong actuate the private MTActuator of every
// multitouch device (actuation IDs 3/4/6, HapticKey's), resolved with
// dlopen at first use, and fall back to alignment / levelChange when the
// private framework is unavailable. Haptics only actuate on Force Touch
// hardware while a finger is on the pad; the system decides.

import (
	"sync"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
)

const c4HapticSupported = true

const (
	c4NSHapticGeneric     = 0
	c4NSHapticAlignment   = 1
	c4NSHapticLevelChange = 2
	c4NSHapticTimeNow     = 1

	c4CFUTF8      = 0x08000100
	c4CFNumberI64 = 4
)

type c4Actuators struct {
	refs    []uintptr
	actuate func(ref uintptr, id int32, a uint32, b, c float32) int32
}

var (
	c4HapOnce sync.Once
	c4HapAct  *c4Actuators
)

// c4OpenActuators is PrivateActuator.init: nil when the framework, the
// symbols or every device is missing.
func c4OpenActuators() *c4Actuators {
	mt, err := purego.Dlopen("/System/Library/PrivateFrameworks/MultitouchSupport.framework/MultitouchSupport", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return nil
	}
	iokit, err := purego.Dlopen("/System/Library/Frameworks/IOKit.framework/IOKit", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return nil
	}
	cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return nil
	}
	for _, s := range []struct {
		lib  uintptr
		name string
	}{{mt, "MTActuatorCreateFromDeviceID"}, {mt, "MTActuatorOpen"}, {mt, "MTActuatorActuate"}} {
		if _, err := purego.Dlsym(s.lib, s.name); err != nil {
			return nil
		}
	}
	var (
		create         func(id uint64) uintptr
		open           func(ref uintptr) int32
		act            func(ref uintptr, id int32, a uint32, b, c float32) int32
		matching       func(name string) uintptr
		getServices    func(port uint32, match uintptr, it *uint32) int32
		iterNext       func(it uint32) uint32
		objRelease     func(obj uint32) int32
		createProperty func(entry uint32, key uintptr, alloc uintptr, opts uint32) uintptr
		strCreate      func(alloc uintptr, s string, enc uint32) uintptr
		numValue       func(num uintptr, typ int, out *int64) bool
		getTypeID      func(ref uintptr) uintptr
		numTypeID      func() uintptr
		release        func(ref uintptr)
	)
	purego.RegisterLibFunc(&create, mt, "MTActuatorCreateFromDeviceID")
	purego.RegisterLibFunc(&open, mt, "MTActuatorOpen")
	purego.RegisterLibFunc(&act, mt, "MTActuatorActuate")
	purego.RegisterLibFunc(&matching, iokit, "IOServiceMatching")
	purego.RegisterLibFunc(&getServices, iokit, "IOServiceGetMatchingServices")
	purego.RegisterLibFunc(&iterNext, iokit, "IOIteratorNext")
	purego.RegisterLibFunc(&objRelease, iokit, "IOObjectRelease")
	purego.RegisterLibFunc(&createProperty, iokit, "IORegistryEntryCreateCFProperty")
	purego.RegisterLibFunc(&strCreate, cf, "CFStringCreateWithCString")
	purego.RegisterLibFunc(&numValue, cf, "CFNumberGetValue")
	purego.RegisterLibFunc(&getTypeID, cf, "CFGetTypeID")
	purego.RegisterLibFunc(&numTypeID, cf, "CFNumberGetTypeID")
	purego.RegisterLibFunc(&release, cf, "CFRelease")

	key := strCreate(0, "Multitouch ID", c4CFUTF8)
	if key == 0 {
		return nil
	}
	defer release(key)
	match := matching("AppleMultitouchDevice") // consumed by getServices
	if match == 0 {
		return nil
	}
	var it uint32
	if getServices(0, match, &it) != 0 {
		return nil
	}
	var ids []uint64
	for {
		svc := iterNext(it)
		if svc == 0 {
			break
		}
		if p := createProperty(svc, key, 0, 0); p != 0 {
			var v int64
			if getTypeID(p) == numTypeID() && numValue(p, c4CFNumberI64, &v) {
				ids = append(ids, uint64(v))
			}
			release(p)
		}
		objRelease(svc)
	}
	objRelease(it)
	out := &c4Actuators{actuate: act}
	for _, id := range ids {
		if ref := create(id); ref != 0 {
			if open(ref) == 0 {
				out.refs = append(out.refs, ref)
			} else {
				release(ref)
			}
		}
	}
	if len(out.refs) == 0 {
		return nil
	}
	return out
}

// tick actuates every device; false when none took it.
func (m *c4Actuators) tick(id int32) bool {
	ok := false
	for _, ref := range m.refs {
		if m.actuate(ref, id, 0, 0, 0) == 0 {
			ok = true
		}
	}
	return ok
}

func c4NSHaptic(pattern int) {
	sel := objc.RegisterName
	cls := objc.GetClass("NSHapticFeedbackManager")
	if cls == 0 {
		return
	}
	p := objc.ID(cls).Send(sel("defaultPerformer"))
	if p == 0 {
		return
	}
	p.Send(sel("performFeedbackPattern:performanceTime:"), pattern, c4NSHapticTimeNow)
}

// c4HapticPulse is performPulse, on the main thread (never waited for:
// a late detent is worse than a dropped one).
func c4HapticPulse(pulse string) {
	go mygo.RunOnMain(func() {
		switch pulse {
		case "weak", "medium", "strong":
			c4HapOnce.Do(func() { c4HapAct = c4OpenActuators() })
			id := int32(6)
			switch pulse {
			case "weak":
				id = 3
			case "medium":
				id = 4
			}
			if c4HapAct != nil && c4HapAct.tick(id) {
				return
			}
			if pulse == "weak" {
				c4NSHaptic(c4NSHapticAlignment)
			} else {
				c4NSHaptic(c4NSHapticLevelChange)
			}
		case "alignment":
			c4NSHaptic(c4NSHapticAlignment)
		case "level":
			c4NSHaptic(c4NSHapticLevelChange)
		default:
			c4NSHaptic(c4NSHapticGeneric)
		}
	})
}
