//go:build darwin

package herdr

// ScreenCaptureKit through purego (no cgo): SCShareableContent for the
// displays and windows, an SCStream per capture whose output object (an
// Objective-C class made here) gets the frames as 420v CVPixelBuffers at
// the encoder's size, which go to VideoToolbox as they are
// (z4VTEncoder.EncodeNative), and the sound as float32 PCM.

import (
	"errors"
	"fmt"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

type slCGRect struct {
	X, Y, W, H float64
}

// slABL2 is an AudioBufferList with room for two buffers.
type slABL2 struct {
	Number uint32
	_      uint32
	B      [2]struct {
		Channels uint32
		Size     uint32
		Data     uintptr
	}
}

const (
	slPix420v        = 0x34323076 // kCVPixelFormatType_420YpCbCr8BiPlanarVideoRange
	slPixBGRA        = 0x42475241 // kCVPixelFormatType_32BGRA
	slOutScreen      = 0          // SCStreamOutputTypeScreen
	slOutAudio       = 1          // SCStreamOutputTypeAudio
	slFrameComplete  = 0          // SCFrameStatusComplete
	slNonInterleaved = 1 << 5     // kAudioFormatFlagIsNonInterleaved
	slCFNumberSInt64 = 4
)

var slSCK struct {
	once sync.Once
	err  error

	cfRelease         func(p uintptr)
	cfArrayCount      func(a uintptr) int
	cfArrayAt         func(a uintptr, i int) uintptr
	cfDictGet         func(d, k uintptr) uintptr
	cfNumberGet       func(n uintptr, typ int, out unsafe.Pointer) bool
	pbRetain          func(pb uintptr) uintptr
	pbRelease         func(pb uintptr)
	pbWidth           func(pb uintptr) uintptr
	pbHeight          func(pb uintptr) uintptr
	pbSurface         func(pb uintptr) uintptr // CVPixelBufferGetIOSurface (optional)
	surfUse, surfFree func(surf uintptr)       // IOSurface{Increment,Decrement}UseCount (optional)
	// Optional: reading a frame's pixels (slFrame.Blank).
	pbLock, pbUnlock        func(pb uintptr, flags uint64) int32
	pbFormat                func(pb uintptr) uint32
	pbBase, pbRow           func(pb uintptr) uintptr
	pbPlaneBase, pbPlaneRow func(pb, plane uintptr) uintptr
	sbImage                 func(sbuf uintptr) uintptr
	sbAttachments           func(sbuf uintptr, create bool) uintptr
	sbFormat                func(sbuf uintptr) uintptr
	sbNumSamples            func(sbuf uintptr) int64
	sbAudioList             func(sbuf uintptr, sizeOut *uintptr, abl unsafe.Pointer, ablSize uintptr, a1, a2 uintptr, flags uint32, bb *uintptr) int32
	audioASBD               func(desc uintptr) uintptr
	queueCreate             func(label string, attr uintptr) uintptr
	kFrameStatus            uintptr
	outClass                objc.Class
	live                    sync.Map // output object -> *slSCKCapture
	sel                     func(string) objc.SEL
	sNew, sAlloc            objc.SEL
	sRelease, sRetain       objc.SEL
}

func slLoadSCK() error {
	slSCK.once.Do(func() {
		v := &slSCK
		open := func(path string) uintptr {
			if v.err != nil {
				return 0
			}
			h, err := purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_GLOBAL)
			if err != nil {
				v.err = err
			}
			return h
		}
		fw := func(name string) string { return "/System/Library/Frameworks/" + name + ".framework/" + name }
		sck, cf, cm, cv := open(fw("ScreenCaptureKit")), open(fw("CoreFoundation")), open(fw("CoreMedia")), open(fw("CoreVideo"))
		sys := open("/usr/lib/libSystem.B.dylib")
		if v.err != nil {
			return
		}
		reg := func(fptr any, lib uintptr, name string) {
			p, err := purego.Dlsym(lib, name)
			if err != nil {
				if v.err == nil {
					v.err = err
				}
				return
			}
			purego.RegisterFunc(fptr, p)
		}
		reg(&v.cfRelease, cf, "CFRelease")
		reg(&v.cfArrayCount, cf, "CFArrayGetCount")
		reg(&v.cfArrayAt, cf, "CFArrayGetValueAtIndex")
		reg(&v.cfDictGet, cf, "CFDictionaryGetValue")
		reg(&v.cfNumberGet, cf, "CFNumberGetValue")
		reg(&v.pbRetain, cv, "CVPixelBufferRetain")
		reg(&v.pbRelease, cv, "CVPixelBufferRelease")
		reg(&v.pbWidth, cv, "CVPixelBufferGetWidth")
		reg(&v.pbHeight, cv, "CVPixelBufferGetHeight")
		reg(&v.sbImage, cm, "CMSampleBufferGetImageBuffer")
		reg(&v.sbAttachments, cm, "CMSampleBufferGetSampleAttachmentsArray")
		reg(&v.sbFormat, cm, "CMSampleBufferGetFormatDescription")
		reg(&v.sbNumSamples, cm, "CMSampleBufferGetNumSamples")
		reg(&v.sbAudioList, cm, "CMSampleBufferGetAudioBufferListWithRetainedBlockBuffer")
		reg(&v.audioASBD, cm, "CMAudioFormatDescriptionGetStreamBasicDescription")
		reg(&v.queueCreate, sys, "dispatch_queue_create")
		if v.err != nil {
			return
		}
		// Optional: a frame held for a later encode keeps its IOSurface
		// marked in use (slFrame).
		if ios, err := purego.Dlopen(fw("IOSurface"), purego.RTLD_NOW|purego.RTLD_GLOBAL); err == nil {
			ps, e1 := purego.Dlsym(cv, "CVPixelBufferGetIOSurface")
			pu, e2 := purego.Dlsym(ios, "IOSurfaceIncrementUseCount")
			pf, e3 := purego.Dlsym(ios, "IOSurfaceDecrementUseCount")
			if e1 == nil && e2 == nil && e3 == nil {
				purego.RegisterFunc(&v.pbSurface, ps)
				purego.RegisterFunc(&v.surfUse, pu)
				purego.RegisterFunc(&v.surfFree, pf)
			}
		}
		{
			var ps [6]uintptr
			ok := true
			for i, n := range []string{"CVPixelBufferLockBaseAddress", "CVPixelBufferUnlockBaseAddress", "CVPixelBufferGetPixelFormatType", "CVPixelBufferGetBaseAddress", "CVPixelBufferGetBytesPerRow", "CVPixelBufferGetBaseAddressOfPlane"} {
				p, err := purego.Dlsym(cv, n)
				ok = ok && err == nil && p != 0
				ps[i] = p
			}
			pr, err := purego.Dlsym(cv, "CVPixelBufferGetBytesPerRowOfPlane")
			if ok && err == nil && pr != 0 {
				purego.RegisterFunc(&v.pbLock, ps[0])
				purego.RegisterFunc(&v.pbUnlock, ps[1])
				purego.RegisterFunc(&v.pbFormat, ps[2])
				purego.RegisterFunc(&v.pbBase, ps[3])
				purego.RegisterFunc(&v.pbRow, ps[4])
				purego.RegisterFunc(&v.pbPlaneBase, ps[5])
				purego.RegisterFunc(&v.pbPlaneRow, pr)
			}
		}
		if p, err := purego.Dlsym(sck, "SCStreamFrameInfoStatus"); err == nil && p != 0 {
			v.kFrameStatus = **(**uintptr)(unsafe.Pointer(&p))
		}
		if objc.GetClass("SCStream") == 0 {
			v.err = errors.New("ScreenCaptureKit has no SCStream (macOS 12.3+)")
			return
		}
		v.sel = objc.RegisterName
		v.sNew, v.sAlloc, v.sRelease, v.sRetain = v.sel("new"), v.sel("alloc"), v.sel("release"), v.sel("retain")
		var protos []*objc.Protocol
		for _, name := range []string{"SCStreamOutput", "SCStreamDelegate"} {
			if p := objc.GetProtocol(name); p != nil {
				protos = append(protos, p)
			}
		}
		v.outClass, v.err = objc.RegisterClass("AlmaScreenLiveOutput", objc.GetClass("NSObject"), protos, nil, []objc.MethodDef{
			{Cmd: v.sel("stream:didOutputSampleBuffer:ofType:"), Fn: slOnSample},
			{Cmd: v.sel("stream:didStopWithError:"), Fn: slOnStop},
		})
	})
	return slSCK.err
}

func init() {
	slStartCapture = slStartChecked
	slListSources = slListSCK
	slMainDisplay = func() uint32 {
		if slLoadVD() != nil {
			return 0
		}
		return slVDOwnMain()
	}
}

// slPool runs fn on one OS thread inside an autorelease pool.
func slPool(fn func()) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	// Its own selectors: the virtual display uses it without ScreenCaptureKit loaded.
	pool := objc.ID(objc.GetClass("NSAutoreleasePool")).Send(objc.RegisterName("new"))
	defer pool.Send(objc.RegisterName("drain"))
	fn()
}

func slString(id objc.ID) string {
	if id == 0 {
		return ""
	}
	p := objc.Send[uintptr](id, slSCK.sel("UTF8String"))
	if p == 0 {
		return ""
	}
	n := 0
	for *(*byte)(rtcCPtr(p + uintptr(n))) != 0 {
		n++
	}
	return string(unsafe.Slice((*byte)(rtcCPtr(p)), n))
}

func slNSError(err objc.ID) error {
	if err == 0 {
		return nil
	}
	code := objc.Send[int](err, slSCK.sel("code"))
	return fmt.Errorf("%s (%d)", slString(err.Send(slSCK.sel("localizedDescription"))), code)
}

func slArray(a objc.ID) []objc.ID {
	if a == 0 {
		return nil
	}
	n := objc.Send[uint64](a, slSCK.sel("count"))
	out := make([]objc.ID, 0, n)
	for i := uint64(0); i < n; i++ {
		out = append(out, a.Send(slSCK.sel("objectAtIndex:"), i))
	}
	return out
}

func slResponds(id objc.ID, sel string) bool {
	return objc.Send[bool](id, objc.RegisterName("respondsToSelector:"), objc.RegisterName(sel))
}

// slShareable is SCShareableContent's current content, retained (the
// caller releases it); this asks for the Screen Recording permission when
// the app has none.
func slShareable() (objc.ID, error) {
	if err := slLoadSCK(); err != nil {
		return 0, err
	}
	type res struct {
		content objc.ID
		err     error
	}
	ch := make(chan res, 1)
	block := objc.NewBlock(func(_ objc.Block, content, nserr objc.ID) {
		if content != 0 {
			content.Send(slSCK.sRetain)
		}
		ch <- res{content, slNSError(nserr)}
	})
	defer block.Release()
	slPool(func() {
		objc.ID(objc.GetClass("SCShareableContent")).Send(
			slSCK.sel("getShareableContentExcludingDesktopWindows:onScreenWindowsOnly:completionHandler:"), true, true, block)
	})
	select {
	case r := <-ch:
		if r.err != nil {
			if r.content != 0 {
				r.content.Send(slSCK.sRelease)
			}
			return 0, r.err
		}
		if r.content == 0 {
			return 0, errors.New("ScreenCaptureKit: no shareable content")
		}
		return r.content, nil
	case <-time.After(10 * time.Second):
		return 0, errors.New("ScreenCaptureKit: shareable content timed out")
	}
}

func slListSCK(screens, windows bool) ([]SlSource, error) {
	content, err := slShareable()
	if err != nil {
		return nil, err
	}
	defer content.Send(slSCK.sRelease)
	var out []SlSource
	slPool(func() {
		if screens {
			for i, d := range slArray(content.Send(slSCK.sel("displays"))) {
				id := objc.Send[uint32](d, slSCK.sel("displayID"))
				name := "Entire Screen"
				if i > 0 {
					name = "Screen " + strconv.Itoa(i+1)
				}
				out = append(out, SlSource{ID: "screen:" + strconv.FormatUint(uint64(id), 10) + ":0", Name: name, DisplayID: strconv.FormatUint(uint64(id), 10)})
			}
		}
		if windows {
			for _, w := range slArray(content.Send(slSCK.sel("windows"))) {
				if objc.Send[int](w, slSCK.sel("windowLayer")) != 0 {
					continue
				}
				id := objc.Send[uint32](w, slSCK.sel("windowID"))
				out = append(out, SlSource{ID: "window:" + strconv.FormatUint(uint64(id), 10) + ":0", Name: slString(w.Send(slSCK.sel("title")))})
			}
		}
	})
	return out, nil
}

// slFrame is one captured picture (a retained CVPixelBuffer). Its
// IOSurface is marked in use as well: ScreenCaptureKit reuses a surface
// of its pool by the use count, not the retain count, so a still screen's
// last frame, encoded again to refine it or as a key frame seconds later,
// came out black on the phone until a zoom reconfigured the capture
// (Discord: Been, a headless Mac).
type slFrame struct {
	pb   uintptr
	surf uintptr
	w, h int
	refs atomic.Int32
	// changed: the share of the picture that changed since the capture's
	// last one (sl_change.go), when changedOK.
	changed   float64
	changedOK bool
}

// slNewFrame takes a retained pb.
func slNewFrame(pb uintptr) *slFrame {
	s := &slSCK
	f := &slFrame{pb: pb, w: int(s.pbWidth(pb)), h: int(s.pbHeight(pb))}
	if s.pbSurface != nil {
		if f.surf = s.pbSurface(pb); f.surf != 0 {
			s.surfUse(f.surf)
		}
	}
	f.refs.Store(1)
	return f
}

func (f *slFrame) Size() (int, int)       { return f.w, f.h }
func (f *slFrame) CVPixelBuffer() uintptr { return f.pb }
func (f *slFrame) Retain()                { f.refs.Add(1) }
func (f *slFrame) Release() {
	if f.refs.Add(-1) == 0 {
		if f.surf != 0 {
			slSCK.surfFree(f.surf)
		}
		slSCK.pbRelease(f.pb)
	}
}

// slPix420f is kCVPixelFormatType_420YpCbCr8BiPlanarFullRange.
const slPix420f = 0x34323066

// ChangedShare is the share of the picture that changed since the
// capture's last one, 0..1 (-1: not known); the sender takes small
// changes at a few a second (z4SmallChange).
func (f *slFrame) ChangedShare() float64 {
	if !f.changedOK {
		return -1
	}
	return f.changed
}

// changedSince samples the picture into g and says what share of it
// changed since g's last picture (-1 when its pixels can't be read).
func (f *slFrame) changedSince(g *slGrid) float64 {
	s := &slSCK
	if s.pbLock == nil || f.w < 2 || f.h < 2 {
		return -1
	}
	const readOnly = 1
	if s.pbLock(f.pb, readOnly) != 0 {
		return -1
	}
	defer s.pbUnlock(f.pb, readOnly)
	var base, row uintptr
	px := uintptr(1) // bytes a pixel: the luma plane's, or BGRA's green
	off := uintptr(0)
	switch s.pbFormat(f.pb) {
	case slPix420v, slPix420f:
		base, row = s.pbPlaneBase(f.pb, 0), s.pbPlaneRow(f.pb, 0)
	case slPixBGRA:
		base, row, px, off = s.pbBase(f.pb), s.pbRow(f.pb), 4, 1
	default:
		return -1
	}
	if base == 0 {
		g.reset()
		return -1
	}
	return g.share(f.w, f.h, func(x, y int) byte {
		return *(*byte)(rtcCPtr(base + uintptr(y)*row + uintptr(x)*px + off))
	})
}

// Blank says the picture is all black, sampled on a 160×90 grid (a dark
// terminal's sparse text still counts as lit): a still
// headless Mac's capture handed frames that came out so, the phone black
// until a zoom made a new capture (Discord: Been).
func (f *slFrame) Blank() bool {
	s := &slSCK
	if s.pbLock == nil || f.w < 2 || f.h < 2 {
		return false
	}
	const readOnly = 1
	if s.pbLock(f.pb, readOnly) != 0 {
		return false
	}
	defer s.pbUnlock(f.pb, readOnly)
	var base, row uintptr
	bgra := false
	switch s.pbFormat(f.pb) {
	case slPix420v, slPix420f:
		base, row = s.pbPlaneBase(f.pb, 0), s.pbPlaneRow(f.pb, 0)
	case slPixBGRA:
		base, row, bgra = s.pbBase(f.pb), s.pbRow(f.pb), true
	default:
		return false
	}
	if base == 0 {
		return false
	}
	const gx, gy, dark = 160, 90, 20
	for j := range gy {
		line := base + uintptr((2*j+1)*f.h/(2*gy))*row
		for i := range gx {
			x := (2*i + 1) * f.w / (2 * gx)
			if bgra {
				px := unsafe.Slice((*byte)(rtcCPtr(line+uintptr(x*4))), 3)
				if px[0] > dark || px[1] > dark || px[2] > dark {
					return false
				}
			} else if *(*byte)(rtcCPtr(line + uintptr(x))) > dark {
				return false
			}
		}
	}
	return true
}

type slSCKCapture struct {
	o       SlCaptureOptions
	nudged  bool // Refresh made the picture 2 px narrower
	stream  objc.ID
	output  objc.ID
	w, h    int
	pw, ph  float64 // the source's size in pixels
	cfgMu   sync.Mutex
	audio   bool
	stopped atomic.Bool
	pcm     []float32
	warned  bool
	// sampleAt is when the stream last handed a picture, idle repeats
	// included (unix nanoseconds; LastSample).
	sampleAt atomic.Int64
	// grid: the last picture's samples, to tell how much a new one
	// changed (sl_change.go; the sample queue only).
	grid slGrid
}

// LastSample is when the stream last handed a picture, a repeat of an
// unchanged screen included (zero before the first).
func (c *slSCKCapture) LastSample() time.Time {
	if n := c.sampleAt.Load(); n != 0 {
		return time.Unix(0, n)
	}
	return time.Time{}
}

func (c *slSCKCapture) Size() (int, int) {
	c.cfgMu.Lock()
	defer c.cfgMu.Unlock()
	return c.w, c.h
}
func (c *slSCKCapture) Audio() bool { return c.audio }

func slStartSCK(o SlCaptureOptions) (SlCapture, error) {
	if o.DisplayID == 0 && o.WindowID == 0 {
		return nil, errors.New("no display or window to capture")
	}
	// Held until the stream runs: a privacy screen put up meanwhile
	// (SlExcludeWindows) finds it in live with its filter, or this finds
	// the screen's windows in slExcl.
	slExcl.mu.Lock()
	defer slExcl.mu.Unlock()
	content, err := slShareable()
	if err != nil {
		return nil, err
	}
	defer content.Send(slSCK.sRelease)
	c := &slSCKCapture{o: o}
	var startErr error
	slPool(func() {
		sel := slSCK.sel
		filter := objc.ID(0)
		if o.DisplayID != 0 {
			for _, d := range slArray(content.Send(sel("displays"))) {
				if objc.Send[uint32](d, sel("displayID")) == o.DisplayID {
					filter, _ = slDisplayFilter(content, d, slExcl.ids)
					break
				}
			}
		} else {
			for _, w := range slArray(content.Send(sel("windows"))) {
				if objc.Send[uint32](w, sel("windowID")) == o.WindowID {
					filter = objc.ID(objc.GetClass("SCContentFilter")).Send(slSCK.sAlloc).Send(sel("initWithDesktopIndependentWindow:"), w)
					break
				}
			}
		}
		if filter == 0 {
			startErr = fmt.Errorf("ScreenCaptureKit: display %d / window %d not found: %w", o.DisplayID, o.WindowID, ErrSlSourceGone)
			return
		}
		defer filter.Send(slSCK.sRelease)
		// The source's size in pixels (macOS 14 tells it; before, points).
		pw, ph := 0.0, 0.0
		if slResponds(filter, "contentRect") {
			r := objc.Send[slCGRect](filter, sel("contentRect"))
			scale := 1.0
			if slResponds(filter, "pointPixelScale") {
				scale = float64(objc.Send[float32](filter, sel("pointPixelScale")))
			}
			pw, ph = r.W*scale, r.H*scale
		}
		if pw < 2 || ph < 2 {
			pw, ph = 1920, 1080
		}
		c.pw, c.ph = pw, ph
		c.w, c.h = slFit(pw, ph, o.MaxW, o.MaxH)
		if o.probe[2] > 0 && o.probe[3] > 0 {
			c.w, c.h = max(o.MaxW, 1), max(o.MaxH, 1)
		}
		c.audio = o.Audio
		cfg := c.config(c.w, c.h, o.FPS)
		defer cfg.Send(slSCK.sRelease)
		c.output = objc.ID(slSCK.outClass).Send(slSCK.sNew)
		slSCK.live.Store(c.output, c)
		c.stream = objc.ID(objc.GetClass("SCStream")).Send(slSCK.sAlloc).Send(sel("initWithFilter:configuration:delegate:"), filter, cfg, c.output)
		if c.stream == 0 {
			startErr = errors.New("ScreenCaptureKit: no stream")
			return
		}
		queue := slSCK.queueCreate("now.alma.screen-live\x00", 0)
		var nserr objc.ID
		if !objc.Send[bool](c.stream, sel("addStreamOutput:type:sampleHandlerQueue:error:"), c.output, slOutScreen, queue, unsafe.Pointer(&nserr)) {
			startErr = fmt.Errorf("ScreenCaptureKit: video output: %v", slNSError(nserr))
			return
		}
		if c.audio {
			nserr = 0
			if !objc.Send[bool](c.stream, sel("addStreamOutput:type:sampleHandlerQueue:error:"), c.output, slOutAudio, queue, unsafe.Pointer(&nserr)) {
				c.audio = false
			}
		}
	})
	if startErr == nil {
		startErr = slStreamCall(c.stream, "startCaptureWithCompletionHandler:")
	}
	if startErr != nil {
		c.release()
		return nil, startErr
	}
	return c, nil
}

// config is a new (+1) SCStreamConfiguration for w×h at fps; audio as
// c.audio, which it clears when the OS cannot capture sound.
func (c *slSCKCapture) config(w, h, fps int) objc.ID {
	sel := slSCK.sel
	cfg := objc.ID(objc.GetClass("SCStreamConfiguration")).Send(slSCK.sNew)
	cfg.Send(sel("setWidth:"), uintptr(w))
	cfg.Send(sel("setHeight:"), uintptr(h))
	cfg.Send(sel("setMinimumFrameInterval:"), z4CMTime{Value: 1, Timescale: int32(max(fps, 1)), Flags: 1})
	pix := uint32(slPix420v)
	if c.o.Full {
		pix = slPixBGRA
	}
	cfg.Send(sel("setPixelFormat:"), pix)
	// The viewer that draws its own pointer gets the picture without the
	// Mac's: one pointer, the one under its finger (SlCaptureOptions).
	cfg.Send(sel("setShowsCursor:"), !c.o.HideCursor)
	cfg.Send(sel("setQueueDepth:"), 5)
	if slResponds(cfg, "setScalesToFit:") {
		cfg.Send(sel("setScalesToFit:"), true)
	}
	if slResponds(cfg, "setPreservesAspectRatio:") {
		cfg.Send(sel("setPreservesAspectRatio:"), true)
	}
	if r := c.o.probe; r[2] > 0 && r[3] > 0 {
		cfg.Send(sel("setSourceRect:"), slCGRect{r[0], r[1], r[2], r[3]})
		if slResponds(cfg, "setColorSpaceName:") {
			cfg.Send(sel("setColorSpaceName:"), slNSString("kCGColorSpaceSRGB"))
		}
	}
	if c.audio && slResponds(cfg, "setCapturesAudio:") {
		cfg.Send(sel("setCapturesAudio:"), true)
		cfg.Send(sel("setSampleRate:"), SlOpusRate)
		cfg.Send(sel("setChannelCount:"), SlOpusChannels)
	} else {
		c.audio = false
	}
	return cfg
}

// Reconfigure changes the picture's box and frame rate while the stream
// runs (a viewer's new quality, a session gone to the background).
func (c *slSCKCapture) Reconfigure(maxW, maxH, fps, srcW, srcH int) error {
	if c.stopped.Load() || c.stream == 0 {
		return errors.New("capture stopped")
	}
	c.cfgMu.Lock()
	defer c.cfgMu.Unlock()
	if maxW <= 0 || maxH <= 0 {
		maxW, maxH = c.o.MaxW, c.o.MaxH
	}
	if fps <= 0 {
		fps = c.o.FPS
	}
	pw, ph := c.pw, c.ph
	if srcW >= 2 && srcH >= 2 {
		pw, ph = float64(srcW), float64(srcH)
	}
	w, h := slFit(pw, ph, maxW, maxH)
	if w == c.w && h == c.h && fps == c.o.FPS {
		c.pw, c.ph = pw, ph
		return nil
	}
	if err := c.apply(w, h, fps); err != nil {
		return err
	}
	c.w, c.h = w, h
	c.pw, c.ph = pw, ph
	c.o.MaxW, c.o.MaxH, c.o.FPS = maxW, maxH, fps
	return nil
}

// Refresh makes the stream hand a new picture, as a zoom does: it is
// sized 2 px narrower (or back), since a configuration that changes
// nothing makes no new frame.
func (c *slSCKCapture) Refresh() error {
	if c.stopped.Load() || c.stream == 0 {
		return errors.New("capture stopped")
	}
	c.cfgMu.Lock()
	defer c.cfgMu.Unlock()
	w := c.w
	if !c.nudged && w > 4 {
		w -= 2
	}
	if err := c.apply(w, c.h, c.o.FPS); err != nil {
		return err
	}
	c.nudged = !c.nudged
	return nil
}

// SetCursorHidden takes the Mac's cursor out of the picture (the viewer
// draws its own pointer) or puts it back, while the stream runs.
func (c *slSCKCapture) SetCursorHidden(hidden bool) error {
	if c.stopped.Load() || c.stream == 0 {
		return errors.New("capture stopped")
	}
	c.cfgMu.Lock()
	defer c.cfgMu.Unlock()
	if c.o.HideCursor == hidden {
		return nil
	}
	was := c.o.HideCursor
	c.o.HideCursor = hidden
	if err := c.apply(c.w, c.h, c.o.FPS); err != nil {
		c.o.HideCursor = was
		return err
	}
	return nil
}

// apply hands the running stream a new configuration (cfgMu held).
func (c *slSCKCapture) apply(w, h, fps int) error {
	var cfg objc.ID
	slPool(func() { cfg = c.config(w, h, fps) })
	defer slPool(func() { cfg.Send(slSCK.sRelease) })
	ch := make(chan error, 1)
	block := objc.NewBlock(func(_ objc.Block, nserr objc.ID) { ch <- slNSError(nserr) })
	defer block.Release()
	slPool(func() { c.stream.Send(slSCK.sel("updateConfiguration:completionHandler:"), cfg, block) })
	select {
	case err := <-ch:
		if err != nil {
			return err
		}
	case <-time.After(10 * time.Second):
		return errors.New("ScreenCaptureKit: updateConfiguration timed out")
	}
	return nil
}

// slStreamCall sends a selector that takes a completion handler(NSError)
// and waits for it.
func slStreamCall(stream objc.ID, sel string) error {
	ch := make(chan error, 1)
	block := objc.NewBlock(func(_ objc.Block, nserr objc.ID) { ch <- slNSError(nserr) })
	defer block.Release()
	slPool(func() { stream.Send(slSCK.sel(sel), block) })
	select {
	case err := <-ch:
		return err
	case <-time.After(10 * time.Second):
		return errors.New("ScreenCaptureKit: " + sel + " timed out")
	}
}

func (c *slSCKCapture) Stop() {
	if c.stopped.Swap(true) {
		return
	}
	if c.stream != 0 {
		_ = slStreamCall(c.stream, "stopCaptureWithCompletionHandler:")
	}
	c.release()
}

func (c *slSCKCapture) release() {
	c.stopped.Store(true)
	// Not while SlExcludeWindows hands the stream a new filter.
	c.cfgMu.Lock()
	defer c.cfgMu.Unlock()
	slPool(func() {
		if c.stream != 0 {
			c.stream.Send(slSCK.sRelease)
			c.stream = 0
		}
		if c.output != 0 {
			// Late samples on the queue find nothing in live.
			slSCK.live.Delete(c.output)
			c.output.Send(slSCK.sRelease)
			c.output = 0
		}
	})
}

func slOnStop(self objc.ID, _ objc.SEL, _ objc.ID, nserr objc.ID) {
	v, ok := slSCK.live.Load(self)
	if !ok {
		return
	}
	c := v.(*slSCKCapture)
	if c.stopped.Load() {
		return
	}
	err := slNSError(nserr)
	if err == nil {
		err = errors.New("the capture stopped")
	}
	if c.o.Stopped != nil {
		go c.o.Stopped(err)
	}
}

func slOnSample(self objc.ID, _ objc.SEL, _ objc.ID, sbuf uintptr, typ int) {
	v, ok := slSCK.live.Load(self)
	if !ok || sbuf == 0 {
		return
	}
	c := v.(*slSCKCapture)
	if c.stopped.Load() {
		return
	}
	switch typ {
	case slOutScreen:
		c.sampleAt.Store(time.Now().UnixNano())
		c.video(sbuf)
	case slOutAudio:
		c.sound(sbuf)
	}
}

func (c *slSCKCapture) video(sbuf uintptr) {
	s := &slSCK
	if c.o.Video == nil {
		return
	}
	// Only complete frames carry a new picture (idle ones repeat).
	if s.kFrameStatus != 0 {
		if arr := s.sbAttachments(sbuf, false); arr != 0 && s.cfArrayCount(arr) > 0 {
			if d := s.cfArrayAt(arr, 0); d != 0 {
				if n := s.cfDictGet(d, s.kFrameStatus); n != 0 {
					var st int64
					if s.cfNumberGet(n, slCFNumberSInt64, unsafe.Pointer(&st)) && st != slFrameComplete {
						return
					}
				}
			}
		}
	}
	pb := s.sbImage(sbuf)
	if pb == 0 {
		return
	}
	s.pbRetain(pb)
	f := slNewFrame(pb)
	f.changed = f.changedSince(&c.grid)
	f.changedOK = f.changed >= 0
	c.o.Video(f)
	f.Release()
}

func (c *slSCKCapture) sound(sbuf uintptr) {
	s := &slSCK
	if c.o.PCM == nil {
		return
	}
	desc := s.sbFormat(sbuf)
	if desc == 0 {
		return
	}
	ap := s.audioASBD(desc)
	if ap == 0 {
		return
	}
	asbd := *(*slASBD)(rtcCPtr(ap))
	if asbd.FormatID != slFmtLPCM || asbd.FormatFlags&1 == 0 || asbd.BitsPerChannel != 32 || asbd.SampleRate != SlOpusRate {
		if !c.warned {
			c.warned = true
			fmt.Printf("screen live: sound in an unexpected format (%v Hz, flags %#x, %d bits), dropped\n", asbd.SampleRate, asbd.FormatFlags, asbd.BitsPerChannel)
		}
		return
	}
	frames := int(s.sbNumSamples(sbuf))
	if frames <= 0 {
		return
	}
	var abl slABL2
	var need, bb uintptr
	if st := s.sbAudioList(sbuf, &need, unsafe.Pointer(&abl), unsafe.Sizeof(abl), 0, 0, 1, &bb); st != 0 {
		return
	}
	defer s.cfRelease(bb)
	ch := int(asbd.ChannelsPerFrame)
	if cap(c.pcm) < frames*2 {
		c.pcm = make([]float32, frames*2)
	}
	pcm := c.pcm[:frames*2]
	plane := func(i int) []float32 {
		b := abl.B[i]
		n := int(b.Size) / 4
		if b.Data == 0 || n == 0 {
			return nil
		}
		return unsafe.Slice((*float32)(rtcCPtr(b.Data)), n)
	}
	if asbd.FormatFlags&slNonInterleaved != 0 {
		l := plane(0)
		r := l
		if abl.Number > 1 {
			r = plane(1)
		}
		if len(l) < frames || len(r) < frames {
			return
		}
		for i := 0; i < frames; i++ {
			pcm[2*i], pcm[2*i+1] = l[i], r[i]
		}
	} else {
		in := plane(0)
		if ch < 1 || len(in) < frames*ch {
			return
		}
		for i := 0; i < frames; i++ {
			l := in[i*ch]
			r := l
			if ch > 1 {
				r = in[i*ch+1]
			}
			pcm[2*i], pcm[2*i+1] = l, r
		}
	}
	c.o.PCM(pcm)
}
