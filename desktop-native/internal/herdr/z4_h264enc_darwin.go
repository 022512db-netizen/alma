//go:build darwin

package herdr

// H.264 encoding with VideoToolbox, through purego (no cgo): a real-time
// VTCompressionSession (low-latency rate control where the OS has it, no
// frame reordering) fed NV12 pixel buffers from the session's pool; its
// output callback turns each sample into Annex B, with the format's SPS
// and PPS before every IDR.

import (
	"errors"
	"fmt"
	"image"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
)

// z4CMTime is CoreMedia's CMTime.
type z4CMTime struct {
	Value     int64
	Timescale int32
	Flags     uint32
	Epoch     int64
}

// z4VTLib is VideoToolbox's compression API, loaded once.
type z4VTLib struct {
	once sync.Once
	err  error

	cfRetain       uintptr
	cfRelease      uintptr
	cfDictCreate   func(alloc uintptr, keys, values *uintptr, n int, kcb, vcb uintptr) uintptr
	cfNumberCreate func(alloc uintptr, typ int, value unsafe.Pointer) uintptr
	keyCB, valueCB uintptr
	cfTrue         uintptr
	cfFalse        uintptr

	create     func(alloc uintptr, w, h int32, codec uint32, spec, srcAttrs, cdAlloc, cb, refcon uintptr, out *uintptr) int32
	setProp    func(session, key, value uintptr) int32
	encode     func(session, pb uintptr, pts, dur z4CMTime, props, refcon uintptr, flags *uint32) int32
	invalidate func(session uintptr)
	getPool    func(session uintptr) uintptr
	prepare    func(session uintptr) int32

	poolCreate  func(alloc, pool uintptr, out *uintptr) int32
	pbLock      func(pb uintptr, flags uint64) int32
	pbUnlock    func(pb uintptr, flags uint64) int32
	pbPlaneBase func(pb uintptr, plane uintptr) uintptr
	pbPlaneRow  func(pb uintptr, plane uintptr) uintptr

	sampleData   func(sbuf uintptr) uintptr
	sampleFormat func(sbuf uintptr) uintptr
	blockLen     func(bb uintptr) uintptr
	blockCopy    func(bb uintptr, offset, n uintptr, dst unsafe.Pointer) int32
	paramSet     func(desc uintptr, i uintptr, ptr *uintptr, size *uintptr, count *uintptr, nalLen *int32) int32
	paramSetHEVC func(desc uintptr, i uintptr, ptr *uintptr, size *uintptr, count *uintptr, nalLen *int32) int32

	kRealTime, kProfile, kBitRate, kReorder, kMaxKeyInt, kFrameRate, kLowLatency, kForceKey uintptr
	kPixFmt, kWidth, kHeight                                                                uintptr
	kRequireHW                                                                              uintptr
	profiles                                                                                map[string]uintptr

	callback uintptr
	mu       sync.Mutex
	live     map[uintptr]*z4VTEncoder
	next     uintptr
}

var z4VTE z4VTLib

func init() {
	z4NewH264 = z4NewVTE
	z4H264Profiles = func() []string {
		if z4LoadVTE() != nil {
			return nil
		}
		return []string{"high", "main", "baseline"}
	}
	z4HEVC444 = z4VTHEVC444
}

var (
	z4HEVC444Once sync.Once
	z4HEVC444OK   bool
)

// z4VTHEVC444 tells whether the hardware encodes HEVC from 4:4:4 pictures
// (Apple silicon's media engine does; the stream is then RExt 4:4:4).
func z4VTHEVC444() bool {
	z4HEVC444Once.Do(func() {
		if z4LoadVTE() != nil || z4VTE.paramSetHEVC == nil || z4VTE.kRequireHW == 0 {
			return
		}
		if e, err := z4NewVTE(256, 256, z4ProfHEVC444, 1_000_000, func([]byte, bool) {}); err == nil {
			z4HEVC444OK = true
			e.Close()
		}
	})
	return z4HEVC444OK
}

func z4LoadVTE() error {
	z4VTE.once.Do(func() {
		v := &z4VTE
		open := func(name string) uintptr {
			if v.err != nil {
				return 0
			}
			h, err := purego.Dlopen("/System/Library/Frameworks/"+name+".framework/"+name, purego.RTLD_NOW|purego.RTLD_GLOBAL)
			if err != nil {
				v.err = err
			}
			return h
		}
		cf, cm, vt, cv := open("CoreFoundation"), open("CoreMedia"), open("VideoToolbox"), open("CoreVideo")
		if v.err != nil {
			return
		}
		sym := func(lib uintptr, name string) uintptr {
			p, err := purego.Dlsym(lib, name)
			if err != nil && v.err == nil {
				v.err = err
			}
			return p
		}
		reg := func(fptr any, lib uintptr, name string) {
			if p := sym(lib, name); p != 0 {
				purego.RegisterFunc(fptr, p)
			}
		}
		// A constant (a CFStringRef or CFBooleanRef global); 0 when the
		// OS is too old to have it.
		konst := func(lib uintptr, name string) uintptr {
			p, err := purego.Dlsym(lib, name)
			if err != nil || p == 0 {
				return 0
			}
			return **(**uintptr)(unsafe.Pointer(&p))
		}
		v.cfRetain = sym(cf, "CFRetain")
		v.cfRelease = sym(cf, "CFRelease")
		reg(&v.cfDictCreate, cf, "CFDictionaryCreate")
		reg(&v.cfNumberCreate, cf, "CFNumberCreate")
		v.keyCB = sym(cf, "kCFTypeDictionaryKeyCallBacks")
		v.valueCB = sym(cf, "kCFTypeDictionaryValueCallBacks")
		v.cfTrue, v.cfFalse = konst(cf, "kCFBooleanTrue"), konst(cf, "kCFBooleanFalse")
		reg(&v.create, vt, "VTCompressionSessionCreate")
		reg(&v.setProp, vt, "VTSessionSetProperty")
		reg(&v.encode, vt, "VTCompressionSessionEncodeFrame")
		reg(&v.invalidate, vt, "VTCompressionSessionInvalidate")
		reg(&v.getPool, vt, "VTCompressionSessionGetPixelBufferPool")
		reg(&v.prepare, vt, "VTCompressionSessionPrepareToEncodeFrames")
		reg(&v.poolCreate, cv, "CVPixelBufferPoolCreatePixelBuffer")
		reg(&v.pbLock, cv, "CVPixelBufferLockBaseAddress")
		reg(&v.pbUnlock, cv, "CVPixelBufferUnlockBaseAddress")
		reg(&v.pbPlaneBase, cv, "CVPixelBufferGetBaseAddressOfPlane")
		reg(&v.pbPlaneRow, cv, "CVPixelBufferGetBytesPerRowOfPlane")
		reg(&v.sampleData, cm, "CMSampleBufferGetDataBuffer")
		reg(&v.sampleFormat, cm, "CMSampleBufferGetFormatDescription")
		reg(&v.blockLen, cm, "CMBlockBufferGetDataLength")
		reg(&v.blockCopy, cm, "CMBlockBufferCopyDataBytes")
		reg(&v.paramSet, cm, "CMVideoFormatDescriptionGetH264ParameterSetAtIndex")
		if p, err := purego.Dlsym(cm, "CMVideoFormatDescriptionGetHEVCParameterSetAtIndex"); err == nil && p != 0 {
			purego.RegisterFunc(&v.paramSetHEVC, p)
		}
		if v.err != nil {
			return
		}
		v.kRealTime = konst(vt, "kVTCompressionPropertyKey_RealTime")
		v.kProfile = konst(vt, "kVTCompressionPropertyKey_ProfileLevel")
		v.kBitRate = konst(vt, "kVTCompressionPropertyKey_AverageBitRate")
		v.kReorder = konst(vt, "kVTCompressionPropertyKey_AllowFrameReordering")
		v.kMaxKeyInt = konst(vt, "kVTCompressionPropertyKey_MaxKeyFrameInterval")
		v.kFrameRate = konst(vt, "kVTCompressionPropertyKey_ExpectedFrameRate")
		v.kLowLatency = konst(vt, "kVTVideoEncoderSpecification_EnableLowLatencyRateControl")
		v.kRequireHW = konst(vt, "kVTVideoEncoderSpecification_RequireHardwareAcceleratedVideoEncoder")
		v.kForceKey = konst(vt, "kVTEncodeFrameOptionKey_ForceKeyFrame")
		v.kPixFmt = konst(cv, "kCVPixelBufferPixelFormatTypeKey")
		v.kWidth = konst(cv, "kCVPixelBufferWidthKey")
		v.kHeight = konst(cv, "kCVPixelBufferHeightKey")
		pick := func(names ...string) uintptr {
			for _, n := range names {
				if k := konst(vt, n); k != 0 {
					return k
				}
			}
			return 0
		}
		// The phone's decoder advertises Constrained High (640c1f) and
		// Constrained Baseline (42e01f): no B-frames either way.
		v.profiles = map[string]uintptr{
			"high":     pick("kVTProfileLevel_H264_ConstrainedHigh_AutoLevel", "kVTProfileLevel_H264_High_AutoLevel"),
			"main":     pick("kVTProfileLevel_H264_Main_AutoLevel"),
			"baseline": pick("kVTProfileLevel_H264_ConstrainedBaseline_AutoLevel", "kVTProfileLevel_H264_Baseline_AutoLevel"),
		}
		if v.kRealTime == 0 || v.kBitRate == 0 || v.kForceKey == 0 || v.kPixFmt == 0 || v.cfTrue == 0 {
			v.err = errors.New("VideoToolbox: compression keys missing")
			return
		}
		v.live = map[uintptr]*z4VTEncoder{}
		// (outputCallbackRefCon, sourceFrameRefCon, status, infoFlags,
		// sampleBuffer)
		v.callback = purego.NewCallback(func(refCon, _ uintptr, status uintptr, _ uintptr, sbuf uintptr) {
			v.mu.Lock()
			e := v.live[refCon]
			v.mu.Unlock()
			if e != nil {
				e.output(int32(uint32(status)), sbuf)
			}
		})
	})
	return z4VTE.err
}

func z4VTCall(fn uintptr, args ...uintptr) uintptr {
	r, _, _ := purego.SyscallN(fn, args...)
	return r
}

type z4VTEncoder struct {
	id      uintptr
	session uintptr
	pool    uintptr
	w, h    int
	out     Z4H264Out
	keyOpts uintptr
	// hevc: H.265 from 4:4:4 pictures (z4ProfHEVC444)
	hevc bool
	// broken: non-zero OSStatus delivered by VT's async output callback
	// (e.g. kVTInvalidSessionErr after display reconfiguration/sleep),
	// checked before the next encode so Z4RTCSend recreates the session.
	broken atomic.Int32

	pb    uintptr
	flags uint32
	// the output callback's out-parameters (heap: a goroutine stack moves)
	ptr, size, count uintptr
	nalLen           int32
	buf              []byte
}

func (v *z4VTLib) dict(keys, values []uintptr) uintptr {
	return v.cfDictCreate(0, &keys[0], &values[0], len(keys), v.keyCB, v.valueCB)
}

func (v *z4VTLib) num(n int32) uintptr {
	return v.cfNumberCreate(0, 3 /* kCFNumberSInt32Type */, unsafe.Pointer(&n))
}

func z4NewVTE(w, h int, profile string, bps int, out Z4H264Out) (Z4H264, error) {
	if err := z4LoadVTE(); err != nil {
		return nil, err
	}
	v := &z4VTE
	if w <= 0 || h <= 0 || w%2 != 0 || h%2 != 0 {
		return nil, fmt.Errorf("VideoToolbox: bad size %dx%d", w, h)
	}
	hevc := profile == z4ProfHEVC444
	if hevc && (v.paramSetHEVC == nil || v.kRequireHW == 0) {
		return nil, errors.New("VideoToolbox: no HEVC")
	}
	v.mu.Lock()
	v.next++
	e := &z4VTEncoder{id: v.next, w: w, h: h, out: out, hevc: hevc}
	v.live[e.id] = e
	v.mu.Unlock()

	// HEVC is made from 4:4:4 pictures, which keeps the stream 4:4:4
	// (RExt): text's coloured edges stay sharp. A captured BGRA picture
	// is converted by the encoder itself.
	codec, pix := uint32(0x61766331 /* 'avc1' */), int32(0x34323076 /* '420v' */)
	if hevc {
		codec, pix = 0x68766331 /* 'hvc1' */, 0x34343476 /* '444v' */
	}
	nw, nh, nf := v.num(int32(w)), v.num(int32(h)), v.num(pix)
	src := v.dict([]uintptr{v.kPixFmt, v.kWidth, v.kHeight}, []uintptr{nf, nw, nh})
	z4VTCall(v.cfRelease, nw)
	z4VTCall(v.cfRelease, nh)
	z4VTCall(v.cfRelease, nf)
	defer z4VTCall(v.cfRelease, src)
	st := int32(-1)
	if hevc {
		// Software HEVC 4:4:4 is too slow to be live: hardware or nothing.
		// No low-latency rate control: with it the encoder makes 4:2:0
		// (Main) whatever it is fed; real-time mode keeps 4:4:4.
		spec := v.dict([]uintptr{v.kRequireHW}, []uintptr{v.cfTrue})
		st = v.create(0, int32(w), int32(h), codec, spec, src, 0, v.callback, e.id, &e.session)
		z4VTCall(v.cfRelease, spec)
	} else {
		if v.kLowLatency != 0 {
			spec := v.dict([]uintptr{v.kLowLatency}, []uintptr{v.cfTrue})
			st = v.create(0, int32(w), int32(h), codec, spec, src, 0, v.callback, e.id, &e.session)
			z4VTCall(v.cfRelease, spec)
		}
		if st != 0 {
			e.session = 0
			st = v.create(0, int32(w), int32(h), codec, 0, src, 0, v.callback, e.id, &e.session)
		}
	}
	if st != 0 {
		e.session = 0
		e.Close()
		return nil, fmt.Errorf("VTCompressionSessionCreate: %d", st)
	}
	v.setProp(e.session, v.kRealTime, v.cfTrue)
	if v.kReorder != 0 {
		v.setProp(e.session, v.kReorder, v.cfFalse)
	}
	if p := v.profiles[profile]; p != 0 && v.kProfile != 0 {
		if st := v.setProp(e.session, v.kProfile, p); st != 0 {
			e.Close()
			return nil, fmt.Errorf("VideoToolbox: profile %s: %d", profile, st)
		}
	}
	if v.kMaxKeyInt != 0 {
		// Key frames come when the phone asks (PLI) or the bitrate grew;
		// one every 20s at most bounds a lost one.
		n := v.num(600)
		v.setProp(e.session, v.kMaxKeyInt, n)
		z4VTCall(v.cfRelease, n)
	}
	if v.kFrameRate != 0 {
		n := v.num(30)
		v.setProp(e.session, v.kFrameRate, n)
		z4VTCall(v.cfRelease, n)
	}
	e.SetBitrate(bps)
	v.prepare(e.session)
	e.keyOpts = v.dict([]uintptr{v.kForceKey}, []uintptr{v.cfTrue})
	if e.pool = v.getPool(e.session); e.pool == 0 {
		e.Close()
		return nil, errors.New("VideoToolbox: no pixel buffer pool")
	}
	return e, nil
}

func (e *z4VTEncoder) SetBitrate(bps int) {
	v := &z4VTE
	if e.session == 0 || bps <= 0 {
		return
	}
	n := v.num(int32(bps))
	v.setProp(e.session, v.kBitRate, n)
	z4VTCall(v.cfRelease, n)
}

func (e *z4VTEncoder) Encode(img *image.RGBA, ts time.Duration, key bool) error {
	v := &z4VTE
	if e.session == 0 {
		return errors.New("VideoToolbox: closed")
	}
	if st := e.broken.Load(); st != 0 {
		return fmt.Errorf("VideoToolbox: session failed (%d)", st)
	}
	if img.Rect.Dx() < e.w || img.Rect.Dy() < e.h {
		return fmt.Errorf("VideoToolbox: picture %v smaller than %dx%d", img.Rect, e.w, e.h)
	}
	e.pb = 0
	if st := v.poolCreate(0, e.pool, &e.pb); st != 0 || e.pb == 0 {
		return fmt.Errorf("CVPixelBufferPoolCreatePixelBuffer: %d", st)
	}
	defer z4VTCall(v.cfRelease, e.pb)
	if st := v.pbLock(e.pb, 0); st != 0 {
		return fmt.Errorf("CVPixelBufferLockBaseAddress: %d", st)
	}
	yb, ys := v.pbPlaneBase(e.pb, 0), int(v.pbPlaneRow(e.pb, 0))
	cb, cs := v.pbPlaneBase(e.pb, 1), int(v.pbPlaneRow(e.pb, 1))
	cw := e.w
	if e.hevc {
		cw = 2 * e.w // 4:4:4: a Cb,Cr pair for every pixel
	}
	if yb == 0 || cb == 0 || ys < e.w || cs < cw {
		v.pbUnlock(e.pb, 0)
		return errors.New("VideoToolbox: pixel buffer has no planes")
	}
	y := unsafe.Slice((*byte)(rtcCPtr(yb)), ys*e.h)
	if e.hevc {
		uv := unsafe.Slice((*byte)(rtcCPtr(cb)), cs*e.h)
		z4ToYUV444(img, e.w, e.h, y, ys, uv, cs)
	} else {
		uv := unsafe.Slice((*byte)(rtcCPtr(cb)), cs*(e.h/2))
		z4ToYUV(img, e.w, e.h, y, ys, uv, uv[1:], cs, 2)
	}
	v.pbUnlock(e.pb, 0)
	props := uintptr(0)
	if key {
		props = e.keyOpts
	}
	pts := z4CMTime{Value: ts.Microseconds(), Timescale: 1_000_000, Flags: 1 /* valid */}
	dur := z4CMTime{} // invalid: unknown
	if st := v.encode(e.session, e.pb, pts, dur, props, 0, &e.flags); st != 0 {
		return fmt.Errorf("VTCompressionSessionEncodeFrame: %d", st)
	}
	return nil
}

// z4CVFrame is a native frame that is a CVPixelBuffer (a ScreenCaptureKit
// capture, sl_sck_darwin.go).
type z4CVFrame interface {
	CVPixelBuffer() uintptr
}

// EncodeNative encodes a captured CVPixelBuffer as it is (no copy): the
// capture is made at the encoder's size in the session's pixel format.
func (e *z4VTEncoder) EncodeNative(f Z4NativeFrame, ts time.Duration, key bool) error {
	v := &z4VTE
	if e.session == 0 {
		return errors.New("VideoToolbox: closed")
	}
	if st := e.broken.Load(); st != 0 {
		return fmt.Errorf("VideoToolbox: session failed (%d)", st)
	}
	cf, ok := f.(z4CVFrame)
	if !ok || cf.CVPixelBuffer() == 0 {
		return errors.New("VideoToolbox: not a pixel buffer")
	}
	props := uintptr(0)
	if key {
		props = e.keyOpts
	}
	pts := z4CMTime{Value: ts.Microseconds(), Timescale: 1_000_000, Flags: 1 /* valid */}
	if st := v.encode(e.session, cf.CVPixelBuffer(), pts, z4CMTime{}, props, 0, &e.flags); st != 0 {
		return fmt.Errorf("VTCompressionSessionEncodeFrame: %d", st)
	}
	return nil
}

// output is the session's callback: the sample as Annex B.
func (e *z4VTEncoder) output(status int32, sbuf uintptr) {
	if status != 0 {
		e.broken.Store(status)
		e.out(nil, false)
		return
	}
	if sbuf == 0 {
		// Dropped by rate control: nothing went out for it.
		e.out(nil, false)
		return
	}
	v := &z4VTE
	bb := v.sampleData(sbuf)
	if bb == 0 {
		return
	}
	n := v.blockLen(bb)
	if n == 0 {
		return
	}
	if cap(e.buf) < int(n) {
		e.buf = make([]byte, n)
	}
	raw := e.buf[:n]
	if v.blockCopy(bb, 0, n, unsafe.Pointer(&raw[0])) != 0 {
		return
	}
	au := z4AnnexB(nil, raw)
	key, hasPS := z4IsIDR(au), z4HasSPS(au)
	get, sets := v.paramSet, uintptr(2) // SPS, PPS
	if e.hevc {
		key, hasPS = z4HEVCIsIRAP(au), z4HEVCHasSPS(au)
		get, sets = v.paramSetHEVC, 3 // VPS, SPS, PPS
	}
	if key && !hasPS {
		var params []byte
		if desc := v.sampleFormat(sbuf); desc != 0 {
			for i := uintptr(0); i < sets; i++ {
				if get(desc, i, &e.ptr, &e.size, &e.count, &e.nalLen) != 0 || e.ptr == 0 || e.size == 0 {
					params = nil
					break
				}
				params = append(params, 0, 0, 0, 1)
				params = append(params, unsafe.Slice((*byte)(rtcCPtr(e.ptr)), e.size)...)
			}
		}
		au = append(params, au...)
	}
	if len(au) > 0 {
		e.out(au, key)
	}
}

func (e *z4VTEncoder) Close() {
	v := &z4VTE
	if e.session != 0 {
		v.invalidate(e.session)
		z4VTCall(v.cfRelease, e.session)
		e.session = 0
	}
	if e.keyOpts != 0 {
		z4VTCall(v.cfRelease, e.keyOpts)
		e.keyOpts = 0
	}
	v.mu.Lock()
	delete(v.live, e.id)
	v.mu.Unlock()
}
