//go:build darwin

package herdr

// H.264 decoding with VideoToolbox, through purego (no cgo): a
// VTDecompressionSession made from the stream's SPS/PPS, made again when
// they change, decoding synchronously into 32BGRA pixel buffers that are
// swizzled into the frames' RGBA buffers.

import (
	"bytes"
	"fmt"
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

var rtcVT struct {
	once sync.Once
	err  error

	cfRelease          uintptr // the per-frame calls are raw (SyscallN): no allocation
	cfDictionaryCreate func(alloc uintptr, keys, values *uintptr, n int, kcb, vcb uintptr) uintptr
	cfNumberCreate     func(alloc uintptr, typ int, value unsafe.Pointer) uintptr
	keyCallBacks       uintptr
	valueCallBacks     uintptr

	formatFromH264    func(alloc uintptr, n uintptr, ptrs *uintptr, sizes *uintptr, nalLen int32, out *uintptr) int32
	formatFromHEVC    func(alloc uintptr, n uintptr, ptrs *uintptr, sizes *uintptr, nalLen int32, ext uintptr, out *uintptr) int32
	hwDecodes         func(codec uint32) bool
	blockCreate       uintptr
	blockReplace      uintptr
	sampleCreateReady uintptr

	sessionCreate     func(alloc, format, spec, attrs uintptr, record *[2]uintptr, out *uintptr) int32
	sessionDecode     uintptr
	sessionWait       uintptr
	sessionInvalidate func(session uintptr)

	pbLock   uintptr
	pbUnlock uintptr
	pbBase   uintptr
	pbStride uintptr
	pbWidth  uintptr
	pbHeight uintptr
	pixFmt   uintptr // kCVPixelBufferPixelFormatTypeKey

	callback uintptr
	mu       sync.Mutex
	live     map[uintptr]*rtcVTDecoder
	next     uintptr
}

func init() {
	rtcNewDecoder = rtcNewVT
	rtcNewHEVCDecoder = func() (rtcDecoder, error) {
		d, err := rtcNewVT()
		if err != nil {
			return nil, err
		}
		if rtcVT.formatFromHEVC == nil {
			d.Close()
			return nil, fmt.Errorf("VideoToolbox: no HEVC")
		}
		d.(*rtcVTDecoder).hevc = true
		return d, nil
	}
	rtcHEVCDecodes = func() bool {
		// Apple silicon decodes it in hardware; an Intel Mac would in
		// software, too slowly for a live screen.
		return runtime.GOARCH == "arm64" && rtcLoadVT() == nil && rtcVT.formatFromHEVC != nil &&
			rtcVT.hwDecodes != nil && rtcVT.hwDecodes(0x68766331 /* 'hvc1' */)
	}
}

func rtcLoadVT() error {
	rtcVT.once.Do(func() {
		open := func(name string) uintptr {
			if rtcVT.err != nil {
				return 0
			}
			h, err := purego.Dlopen("/System/Library/Frameworks/"+name+".framework/"+name, purego.RTLD_NOW|purego.RTLD_GLOBAL)
			if err != nil {
				rtcVT.err = err
			}
			return h
		}
		cf, cm, vt, cv := open("CoreFoundation"), open("CoreMedia"), open("VideoToolbox"), open("CoreVideo")
		if rtcVT.err != nil {
			return
		}
		sym := func(lib uintptr, name string) uintptr {
			p, err := purego.Dlsym(lib, name)
			if err != nil && rtcVT.err == nil {
				rtcVT.err = err
			}
			return p
		}
		v := &rtcVT
		v.cfRelease = sym(cf, "CFRelease")
		purego.RegisterLibFunc(&v.cfDictionaryCreate, cf, "CFDictionaryCreate")
		purego.RegisterLibFunc(&v.cfNumberCreate, cf, "CFNumberCreate")
		v.keyCallBacks = sym(cf, "kCFTypeDictionaryKeyCallBacks")
		v.valueCallBacks = sym(cf, "kCFTypeDictionaryValueCallBacks")
		purego.RegisterLibFunc(&v.formatFromH264, cm, "CMVideoFormatDescriptionCreateFromH264ParameterSets")
		if p, err := purego.Dlsym(cm, "CMVideoFormatDescriptionCreateFromHEVCParameterSets"); err == nil && p != 0 {
			purego.RegisterFunc(&v.formatFromHEVC, p)
		}
		if p, err := purego.Dlsym(vt, "VTIsHardwareDecodeSupported"); err == nil && p != 0 {
			purego.RegisterFunc(&v.hwDecodes, p)
		}
		v.blockCreate = sym(cm, "CMBlockBufferCreateWithMemoryBlock")
		v.blockReplace = sym(cm, "CMBlockBufferReplaceDataBytes")
		v.sampleCreateReady = sym(cm, "CMSampleBufferCreateReady")
		purego.RegisterLibFunc(&v.sessionCreate, vt, "VTDecompressionSessionCreate")
		v.sessionDecode = sym(vt, "VTDecompressionSessionDecodeFrame")
		v.sessionWait = sym(vt, "VTDecompressionSessionWaitForAsynchronousFrames")
		purego.RegisterLibFunc(&v.sessionInvalidate, vt, "VTDecompressionSessionInvalidate")
		v.pbLock = sym(cv, "CVPixelBufferLockBaseAddress")
		v.pbUnlock = sym(cv, "CVPixelBufferUnlockBaseAddress")
		v.pbBase = sym(cv, "CVPixelBufferGetBaseAddress")
		v.pbStride = sym(cv, "CVPixelBufferGetBytesPerRow")
		v.pbWidth = sym(cv, "CVPixelBufferGetWidth")
		v.pbHeight = sym(cv, "CVPixelBufferGetHeight")
		if p := sym(cv, "kCVPixelBufferPixelFormatTypeKey"); p != 0 {
			v.pixFmt = **(**uintptr)(unsafe.Pointer(&p))
		}
		if rtcVT.err != nil {
			return
		}
		v.live = map[uintptr]*rtcVTDecoder{}
		// (refCon, sourceFrameRefCon, status, infoFlags, imageBuffer, pts,
		// duration): the two CMTimes come after, by reference on arm64 and
		// on the stack on amd64, and are not needed.
		v.callback = purego.NewCallback(func(refCon, _ uintptr, status, _ uintptr, image uintptr) {
			v.mu.Lock()
			d := v.live[refCon]
			v.mu.Unlock()
			if d != nil {
				d.output(int32(uint32(status)), image)
			}
		})
	})
	return rtcVT.err
}

// rtcVTCall calls a C function by address; rtcVTStatus is its OSStatus.
func rtcVTCall(fn uintptr, args ...uintptr) uintptr {
	r, _, _ := purego.SyscallN(fn, args...)
	return r
}

func rtcVTStatus(fn uintptr, args ...uintptr) int32 { return int32(uint32(rtcVTCall(fn, args...))) }

type rtcVTDecoder struct {
	id       uintptr
	format   uintptr
	session  uintptr
	vps      []byte
	sps, pps []byte
	au       rtcAU
	hevc     bool
	frames   *rtcFrames
	decoded  bool
	failed   int32

	block, sample, size uintptr
	info                uint32
}

func rtcNewVT() (rtcDecoder, error) {
	if err := rtcLoadVT(); err != nil {
		return nil, err
	}
	v := &rtcVT
	v.mu.Lock()
	v.next++
	d := &rtcVTDecoder{id: v.next}
	v.live[d.id] = d
	v.mu.Unlock()
	return d, nil
}

func (d *rtcVTDecoder) reset() {
	v := &rtcVT
	if d.session != 0 {
		rtcVTCall(v.sessionWait, d.session)
		v.sessionInvalidate(d.session)
		rtcVTCall(v.cfRelease, d.session)
		d.session = 0
	}
	if d.format != 0 {
		rtcVTCall(v.cfRelease, d.format)
		d.format = 0
	}
}

func (d *rtcVTDecoder) open(vps, sps, pps []byte) error {
	v := &rtcVT
	d.reset()
	if d.hevc {
		ptrs := [3]uintptr{uintptr(unsafe.Pointer(&vps[0])), uintptr(unsafe.Pointer(&sps[0])), uintptr(unsafe.Pointer(&pps[0]))}
		sizes := [3]uintptr{uintptr(len(vps)), uintptr(len(sps)), uintptr(len(pps))}
		if st := v.formatFromHEVC(0, 3, &ptrs[0], &sizes[0], 4, 0, &d.format); st != 0 {
			d.format = 0
			return fmt.Errorf("CMVideoFormatDescriptionCreateFromHEVCParameterSets: %d", st)
		}
	} else {
		ptrs := [2]uintptr{uintptr(unsafe.Pointer(&sps[0])), uintptr(unsafe.Pointer(&pps[0]))}
		sizes := [2]uintptr{uintptr(len(sps)), uintptr(len(pps))}
		if st := v.formatFromH264(0, 2, &ptrs[0], &sizes[0], 4, &d.format); st != 0 {
			d.format = 0
			return fmt.Errorf("CMVideoFormatDescriptionCreateFromH264ParameterSets: %d", st)
		}
	}
	bgra := int32(0x42475241) // kCVPixelFormatType_32BGRA
	num := v.cfNumberCreate(0, 3 /* kCFNumberSInt32Type */, unsafe.Pointer(&bgra))
	key, val := v.pixFmt, num
	attrs := v.cfDictionaryCreate(0, &key, &val, 1, v.keyCallBacks, v.valueCallBacks)
	rtcVTCall(v.cfRelease, num)
	record := [2]uintptr{v.callback, d.id}
	st := v.sessionCreate(0, d.format, 0, attrs, &record, &d.session)
	rtcVTCall(v.cfRelease, attrs)
	if st != 0 {
		d.session = 0
		return fmt.Errorf("VTDecompressionSessionCreate: %d", st)
	}
	d.vps = append(d.vps[:0], vps...)
	d.sps = append(d.sps[:0], sps...)
	d.pps = append(d.pps[:0], pps...)
	return nil
}

func (d *rtcVTDecoder) Decode(au []byte, frames *rtcFrames) error {
	v := &rtcVT
	if d.hevc {
		d.au.splitHEVC(au)
	} else {
		d.au.split(au)
	}
	params := d.au.sps != nil && d.au.pps != nil && (!d.hevc || d.au.vps != nil)
	if params && (d.session == 0 || !rtcSameParams(d.au.sps, d.au.pps, d.sps, d.pps) || (d.hevc && !bytes.Equal(d.au.vps, d.vps))) {
		if err := d.open(d.au.vps, d.au.sps, d.au.pps); err != nil {
			return err
		}
	}
	if d.session == 0 {
		return errRTCNeedKey
	}
	if len(d.au.avcc) == 0 {
		return nil
	}
	// Out-parameters live in d (the heap): a goroutine stack can move.
	n := uintptr(len(d.au.avcc))
	d.block, d.sample = 0, 0
	if st := rtcVTStatus(v.blockCreate, 0, 0, n, 0, 0, 0, n, 0, uintptr(unsafe.Pointer(&d.block))); st != 0 {
		return fmt.Errorf("CMBlockBufferCreateWithMemoryBlock: %d", st)
	}
	if st := rtcVTStatus(v.blockReplace, uintptr(unsafe.Pointer(&d.au.avcc[0])), d.block, 0, n); st != 0 {
		rtcVTCall(v.cfRelease, d.block)
		return fmt.Errorf("CMBlockBufferReplaceDataBytes: %d", st)
	}
	d.size = n
	st := rtcVTStatus(v.sampleCreateReady, 0, d.block, d.format, 1, 0, 0, 1, uintptr(unsafe.Pointer(&d.size)), uintptr(unsafe.Pointer(&d.sample)))
	rtcVTCall(v.cfRelease, d.block)
	if st != 0 {
		return fmt.Errorf("CMSampleBufferCreateReady: %d", st)
	}
	d.frames, d.failed = frames, 0
	st = rtcVTStatus(v.sessionDecode, d.session, d.sample, 0, 0, uintptr(unsafe.Pointer(&d.info)))
	rtcVTCall(v.sessionWait, d.session)
	rtcVTCall(v.cfRelease, d.sample)
	d.frames = nil
	if st != 0 || d.failed != 0 {
		if !d.decoded || st == -12909 /* kVTVideoDecoderBadDataErr */ {
			return errRTCNeedKey
		}
		return fmt.Errorf("VTDecompressionSessionDecodeFrame: %d/%d", st, d.failed)
	}
	return nil
}

// output is the session's callback: the decoded picture, swizzled.
func (d *rtcVTDecoder) output(status int32, pb uintptr) {
	if status != 0 || pb == 0 {
		d.failed = status
		if status == 0 {
			d.failed = -1
		}
		return
	}
	frames := d.frames
	if frames == nil {
		return
	}
	v := &rtcVT
	if rtcVTStatus(v.pbLock, pb, 1 /* read only */) != 0 {
		return
	}
	defer rtcVTCall(v.pbUnlock, pb, 1)
	w, h, stride, base := int(rtcVTCall(v.pbWidth, pb)), int(rtcVTCall(v.pbHeight, pb)), int(rtcVTCall(v.pbStride, pb)), rtcVTCall(v.pbBase, pb)
	if w <= 0 || h <= 0 || base == 0 || stride < 4*w {
		return
	}
	dst := frames.back(w, h)
	src := unsafe.Slice(*(**byte)(unsafe.Pointer(&base)), stride*(h-1)+4*w)
	rtcSwizzleBGRA(dst.Pix, dst.Stride, src, stride, w, h)
	frames.publish()
	d.decoded = true
}

func (d *rtcVTDecoder) Close() {
	v := &rtcVT
	v.mu.Lock()
	delete(v.live, d.id)
	v.mu.Unlock()
	d.reset()
}

// rtcSwizzleBGRA copies BGRA rows to RGBA ones, opaque.
func rtcSwizzleBGRA(dst []byte, dstStride int, src []byte, srcStride, w, h int) {
	for y := 0; y < h; y++ {
		s := unsafe.Slice((*uint32)(unsafe.Pointer(&src[y*srcStride])), w)
		o := unsafe.Slice((*uint32)(unsafe.Pointer(&dst[y*dstStride])), w)
		for x, p := range s {
			// little-endian B,G,R,A → R,G,B,A
			o[x] = p&0x0000ff00 | (p>>16)&0xff | (p&0xff)<<16 | 0xff000000
		}
	}
}
