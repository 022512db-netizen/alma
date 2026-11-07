//go:build windows

package herdr

// H.264 decoding with Media Foundation's H.264 decoder MFT (the one in
// msmpeg2vdec.dll every Windows 10/11 ships, absent from N editions
// without the Media Feature Pack), through syscall and COM vtables (no
// cgo): Annex B access units go in as samples, NV12 pictures come out
// into a reused output sample and are converted into the frames' RGBA
// buffers. Low-latency mode makes each picture come out of the call that
// decodes it. Without the MFT RTCVideoSupported is false and the screens
// keep the socket's JPEG stills.

import (
	"fmt"
	"runtime"
	"sync"
	"syscall"
	"unsafe"
)

type rtcGUID struct {
	d1     uint32
	d2, d3 uint16
	d4     [8]byte
}

var (
	rtcCLSIDMSH264Dec   = rtcGUID{0x62ce7e72, 0x4c71, 0x4d20, [8]byte{0xb1, 0x5d, 0x45, 0x28, 0x31, 0xa8, 0x7d, 0x9d}}
	rtcIIDIMFTransform  = rtcGUID{0xbf94c121, 0x5b05, 0x4e6f, [8]byte{0x80, 0x00, 0xba, 0x59, 0x89, 0x61, 0x41, 0x4d}}
	rtcMFMTMajorType    = rtcGUID{0x48eba18e, 0xf8c9, 0x4687, [8]byte{0xbf, 0x11, 0x0a, 0x74, 0xc9, 0xf9, 0x6a, 0x8f}}
	rtcMFMTSubtype      = rtcGUID{0xf7e34c9a, 0x42e8, 0x4714, [8]byte{0xb7, 0x4b, 0xcb, 0x29, 0xd7, 0x2c, 0x35, 0xe5}}
	rtcMFMTFrameSize    = rtcGUID{0x1652c33d, 0xd6b2, 0x4012, [8]byte{0xb8, 0x34, 0x72, 0x03, 0x08, 0x49, 0xa3, 0x7d}}
	rtcMFMTDefaultStide = rtcGUID{0x644b4e48, 0x1e02, 0x4516, [8]byte{0xb0, 0xeb, 0xc0, 0x1c, 0xa9, 0xd4, 0x9a, 0xc6}}
	rtcMFMTAperture     = rtcGUID{0xd7388766, 0x18fe, 0x48c6, [8]byte{0xa1, 0x77, 0xee, 0x89, 0x48, 0x67, 0xc8, 0xc4}}
	rtcMFLowLatency     = rtcGUID{0x9c27891a, 0xed7a, 0x40e1, [8]byte{0x88, 0xe8, 0xb2, 0x27, 0x27, 0xa0, 0x24, 0xee}}
	rtcMFVideo          = rtcGUID{0x73646976, 0x0000, 0x0010, [8]byte{0x80, 0x00, 0x00, 0xaa, 0x00, 0x38, 0x9b, 0x71}}
	rtcMFH264           = rtcGUID{0x34363248, 0x0000, 0x0010, [8]byte{0x80, 0x00, 0x00, 0xaa, 0x00, 0x38, 0x9b, 0x71}}
	rtcMFNV12           = rtcGUID{0x3231564e, 0x0000, 0x0010, [8]byte{0x80, 0x00, 0x00, 0xaa, 0x00, 0x38, 0x9b, 0x71}}
)

const (
	rtcMFNeedMoreInput = 0xc00d6d72
	rtcMFStreamChange  = 0xc00d6d61
	rtcMFNotAccepting  = 0xc00d36b5
)

// vtable slots: IUnknown, IMFAttributes, IMFSample, IMFMediaBuffer,
// IMFTransform.
const (
	rtcRelease = 2

	rtcAttrGetUINT32 = 7
	rtcAttrGetUINT64 = 8
	rtcAttrGetGUID   = 10
	rtcAttrGetBlob   = 15
	rtcAttrSetUINT32 = 21
	rtcAttrSetGUID   = 24

	rtcSampleSetTime     = 36
	rtcSampleSetDuration = 38
	rtcSampleAddBuffer   = 42

	rtcBufLock      = 3
	rtcBufUnlock    = 4
	rtcBufSetLength = 6

	rtcMFTGetOutputStreamInfo   = 7
	rtcMFTGetAttributes         = 8
	rtcMFTGetOutputAvailableTyp = 14
	rtcMFTSetInputType          = 15
	rtcMFTSetOutputType         = 16
	rtcMFTGetOutputCurrentType  = 18
	rtcMFTProcessMessage        = 23
	rtcMFTProcessInput          = 24
	rtcMFTProcessOutput         = 25
)

var rtcMF struct {
	once sync.Once
	err  error

	coCreateInstance     *syscall.LazyProc
	mfCreateMediaType    *syscall.LazyProc
	mfCreateSample       *syscall.LazyProc
	mfCreateMemoryBuffer *syscall.LazyProc
}

func init() { rtcNewDecoder = rtcNewMF }

// rtcCOM calls method i of the COM object obj.
func rtcCOM(obj uintptr, i int, args ...uintptr) uint32 {
	vtbl := *(*uintptr)(rtcCPtr(obj))
	fn := *(*uintptr)(unsafe.Add(rtcCPtr(vtbl), uintptr(i)*unsafe.Sizeof(uintptr(0))))
	var a [8]uintptr
	a[0] = obj
	n := copy(a[1:], args)
	r, _, _ := syscall.SyscallN(fn, a[:n+1]...)
	return uint32(r)
}

func rtcCOMRelease(p *uintptr) {
	if *p != 0 {
		rtcCOM(*p, rtcRelease)
		*p = 0
	}
}

func rtcLoadMF() error {
	rtcMF.once.Do(func() {
		ole, mf := syscall.NewLazyDLL("ole32.dll"), syscall.NewLazyDLL("mfplat.dll")
		v := &rtcMF
		v.coCreateInstance = ole.NewProc("CoCreateInstance")
		v.mfCreateMediaType = mf.NewProc("MFCreateMediaType")
		v.mfCreateSample = mf.NewProc("MFCreateSample")
		v.mfCreateMemoryBuffer = mf.NewProc("MFCreateMemoryBuffer")
		for _, p := range []*syscall.LazyProc{v.coCreateInstance, v.mfCreateMediaType, v.mfCreateSample, v.mfCreateMemoryBuffer} {
			if err := p.Find(); err != nil {
				v.err = err
				return
			}
		}
		// The process joins the multithreaded apartment once, from a thread
		// that stays in it, so COM works from any goroutine's thread.
		runtime.LockOSThread()
		ole.NewProc("CoInitializeEx").Call(0, 0 /* COINIT_MULTITHREADED */)
		if hr, _, _ := mf.NewProc("MFStartup").Call(0x20070 /* MF_VERSION */, 0); uint32(hr) != 0 {
			v.err = fmt.Errorf("MFStartup: %#x", uint32(hr))
		}
		runtime.UnlockOSThread()
	})
	return rtcMF.err
}

// rtcMFOutInfo is MFT_OUTPUT_STREAM_INFO; rtcMFOutData is
// MFT_OUTPUT_DATA_BUFFER.
type rtcMFOutInfo struct{ flags, size, align uint32 }

type rtcMFOutData struct {
	id     uint32
	sample uintptr
	status uint32
	events uintptr
}

type rtcMFDecoder struct {
	mft              uintptr
	outSample, out   uintptr // reused output sample and its buffer
	outSize          uint32
	w, h             int // the picture shown (the display aperture)
	fw, fh, stride   int // the decoded frame's planes
	haveParams       bool
	decoded          bool
	pts              int64
	odb              rtcMFOutData
	info             rtcMFOutInfo
	tmp, inBuf, smpl uintptr
	status           uint32
	u32              uint32
	u64              uint64
	guid             rtcGUID
	area             [4]int32
	lockPtr          uintptr
	lockMax, lockCur uint32
	yuv              rtcYUV420
}

func rtcNewMF() (rtcDecoder, error) {
	if err := rtcLoadMF(); err != nil {
		return nil, err
	}
	v := &rtcMF
	d := &rtcMFDecoder{}
	if hr, _, _ := v.coCreateInstance.Call(uintptr(unsafe.Pointer(&rtcCLSIDMSH264Dec)), 0, 1, /* CLSCTX_INPROC_SERVER */
		uintptr(unsafe.Pointer(&rtcIIDIMFTransform)), uintptr(unsafe.Pointer(&d.mft))); uint32(hr) != 0 {
		return nil, fmt.Errorf("H.264 decoder MFT: %#x", uint32(hr))
	}
	if rtcCOM(d.mft, rtcMFTGetAttributes, uintptr(unsafe.Pointer(&d.tmp))) == 0 && d.tmp != 0 {
		rtcCOM(d.tmp, rtcAttrSetUINT32, uintptr(unsafe.Pointer(&rtcMFLowLatency)), 1)
		rtcCOMRelease(&d.tmp)
	}
	if hr, _, _ := v.mfCreateMediaType.Call(uintptr(unsafe.Pointer(&d.tmp))); uint32(hr) != 0 {
		d.Close()
		return nil, fmt.Errorf("MFCreateMediaType: %#x", uint32(hr))
	}
	rtcCOM(d.tmp, rtcAttrSetGUID, uintptr(unsafe.Pointer(&rtcMFMTMajorType)), uintptr(unsafe.Pointer(&rtcMFVideo)))
	rtcCOM(d.tmp, rtcAttrSetGUID, uintptr(unsafe.Pointer(&rtcMFMTSubtype)), uintptr(unsafe.Pointer(&rtcMFH264)))
	hr := rtcCOM(d.mft, rtcMFTSetInputType, 0, d.tmp, 0)
	rtcCOMRelease(&d.tmp)
	if hr != 0 {
		d.Close()
		return nil, fmt.Errorf("SetInputType: %#x", hr)
	}
	if err := d.setOutputType(); err != nil {
		d.Close()
		return nil, err
	}
	rtcCOM(d.mft, rtcMFTProcessMessage, 0x10000000 /* NOTIFY_BEGIN_STREAMING */, 0)
	rtcCOM(d.mft, rtcMFTProcessMessage, 0x10000003 /* NOTIFY_START_OF_STREAM */, 0)
	return d, nil
}

// setOutputType picks NV12 and reads the frame's geometry.
func (d *rtcMFDecoder) setOutputType() error {
	for i := uintptr(0); ; i++ {
		if hr := rtcCOM(d.mft, rtcMFTGetOutputAvailableTyp, 0, i, uintptr(unsafe.Pointer(&d.tmp))); hr != 0 {
			return fmt.Errorf("no NV12 output: %#x", hr)
		}
		ok := rtcCOM(d.tmp, rtcAttrGetGUID, uintptr(unsafe.Pointer(&rtcMFMTSubtype)), uintptr(unsafe.Pointer(&d.guid))) == 0 && d.guid == rtcMFNV12
		if ok {
			hr := rtcCOM(d.mft, rtcMFTSetOutputType, 0, d.tmp, 0)
			rtcCOMRelease(&d.tmp)
			if hr != 0 {
				return fmt.Errorf("SetOutputType: %#x", hr)
			}
			break
		}
		rtcCOMRelease(&d.tmp)
	}
	d.fw, d.fh, d.stride, d.w, d.h = 0, 0, 0, 0, 0
	if rtcCOM(d.mft, rtcMFTGetOutputCurrentType, 0, uintptr(unsafe.Pointer(&d.tmp))) != 0 {
		return nil
	}
	defer rtcCOMRelease(&d.tmp)
	if rtcCOM(d.tmp, rtcAttrGetUINT64, uintptr(unsafe.Pointer(&rtcMFMTFrameSize)), uintptr(unsafe.Pointer(&d.u64))) == 0 {
		d.fw, d.fh = int(d.u64>>32), int(uint32(d.u64))
	}
	d.stride = d.fw
	if rtcCOM(d.tmp, rtcAttrGetUINT32, uintptr(unsafe.Pointer(&rtcMFMTDefaultStide)), uintptr(unsafe.Pointer(&d.u32))) == 0 && int32(d.u32) >= int32(d.fw) {
		d.stride = int(int32(d.u32))
	}
	d.w, d.h = d.fw, d.fh
	// MFVideoArea: OffsetX, OffsetY (MFOffset), Area (SIZE).
	if rtcCOM(d.tmp, rtcAttrGetBlob, uintptr(unsafe.Pointer(&rtcMFMTAperture)), uintptr(unsafe.Pointer(&d.area)), 16, 0) == 0 {
		if w, h := int(d.area[2]), int(d.area[3]); w > 0 && h > 0 && w <= d.fw && h <= d.fh {
			d.w, d.h = w, h
		}
	}
	return nil
}

func (d *rtcMFDecoder) Decode(au []byte, frames *rtcFrames) error {
	if !d.haveParams {
		// Until the parameter sets come, nothing could decode.
		rtcNALs(au, func(nal []byte) {
			if nal[0]&0x1f == 7 {
				d.haveParams = true
			}
		})
		if !d.haveParams {
			return errRTCNeedKey
		}
	}
	if len(au) == 0 {
		return nil
	}
	if err := d.input(au); err != nil {
		return err
	}
	before := frames.count()
	hr := rtcCOM(d.mft, rtcMFTProcessInput, 0, d.smpl, 0)
	if hr == rtcMFNotAccepting {
		if err := d.drain(frames); err != nil {
			rtcCOMRelease(&d.smpl)
			return err
		}
		hr = rtcCOM(d.mft, rtcMFTProcessInput, 0, d.smpl, 0)
	}
	rtcCOMRelease(&d.smpl)
	if hr != 0 {
		if !d.decoded {
			return errRTCNeedKey
		}
		return fmt.Errorf("ProcessInput: %#x", hr)
	}
	if err := d.drain(frames); err != nil {
		return err
	}
	if frames.count() == before && !d.decoded {
		return errRTCNeedKey
	}
	return nil
}

// input wraps au in a new sample (d.smpl): the MFT may hold on to it.
func (d *rtcMFDecoder) input(au []byte) error {
	v := &rtcMF
	n := uintptr(len(au))
	if hr, _, _ := v.mfCreateMemoryBuffer.Call(n, uintptr(unsafe.Pointer(&d.inBuf))); uint32(hr) != 0 {
		return fmt.Errorf("MFCreateMemoryBuffer: %#x", uint32(hr))
	}
	defer rtcCOMRelease(&d.inBuf)
	if hr := rtcCOM(d.inBuf, rtcBufLock, uintptr(unsafe.Pointer(&d.lockPtr)), 0, 0); hr != 0 {
		return fmt.Errorf("IMFMediaBuffer.Lock: %#x", hr)
	}
	copy(unsafe.Slice(*(**byte)(unsafe.Pointer(&d.lockPtr)), len(au)), au)
	rtcCOM(d.inBuf, rtcBufUnlock)
	rtcCOM(d.inBuf, rtcBufSetLength, n)
	if hr, _, _ := v.mfCreateSample.Call(uintptr(unsafe.Pointer(&d.smpl))); uint32(hr) != 0 {
		return fmt.Errorf("MFCreateSample: %#x", uint32(hr))
	}
	rtcCOM(d.smpl, rtcSampleAddBuffer, d.inBuf)
	rtcCOM(d.smpl, rtcSampleSetTime, uintptr(d.pts))
	rtcCOM(d.smpl, rtcSampleSetDuration, 333333)
	d.pts += 333333
	return nil
}

// drain takes every picture the MFT has ready.
func (d *rtcMFDecoder) drain(frames *rtcFrames) error {
	for {
		if d.outSample == 0 {
			if err := d.newOutSample(); err != nil {
				return err
			}
		}
		rtcCOM(d.out, rtcBufSetLength, 0)
		d.odb = rtcMFOutData{sample: d.outSample}
		hr := rtcCOM(d.mft, rtcMFTProcessOutput, 0, 1, uintptr(unsafe.Pointer(&d.odb)), uintptr(unsafe.Pointer(&d.status)))
		rtcCOMRelease(&d.odb.events)
		switch {
		case hr == rtcMFNeedMoreInput:
			return nil
		case hr == rtcMFStreamChange:
			rtcCOMRelease(&d.out)
			rtcCOMRelease(&d.outSample)
			if err := d.setOutputType(); err != nil {
				return err
			}
		case hr != 0:
			if !d.decoded {
				return errRTCNeedKey
			}
			return fmt.Errorf("ProcessOutput: %#x", hr)
		default:
			d.output(frames)
		}
	}
}

func (d *rtcMFDecoder) newOutSample() error {
	v := &rtcMF
	if rtcCOM(d.mft, rtcMFTGetOutputStreamInfo, 0, uintptr(unsafe.Pointer(&d.info))) != 0 || d.info.size == 0 {
		d.info.size = uint32(max(d.stride, 16) * max(d.fh, 16) * 3 / 2)
	}
	if hr, _, _ := v.mfCreateMemoryBuffer.Call(uintptr(d.info.size), uintptr(unsafe.Pointer(&d.out))); uint32(hr) != 0 {
		return fmt.Errorf("MFCreateMemoryBuffer: %#x", uint32(hr))
	}
	if hr, _, _ := v.mfCreateSample.Call(uintptr(unsafe.Pointer(&d.outSample))); uint32(hr) != 0 {
		rtcCOMRelease(&d.out)
		return fmt.Errorf("MFCreateSample: %#x", uint32(hr))
	}
	rtcCOM(d.outSample, rtcSampleAddBuffer, d.out)
	d.outSize = d.info.size
	return nil
}

// output converts the NV12 picture in the output buffer.
func (d *rtcMFDecoder) output(frames *rtcFrames) {
	if d.w <= 0 || d.h <= 0 || d.stride <= 0 {
		return
	}
	if rtcCOM(d.out, rtcBufLock, uintptr(unsafe.Pointer(&d.lockPtr)), uintptr(unsafe.Pointer(&d.lockMax)), uintptr(unsafe.Pointer(&d.lockCur))) != 0 {
		return
	}
	defer rtcCOM(d.out, rtcBufUnlock)
	ySize := d.stride * d.fh
	need := ySize + d.stride*((d.fh+1)/2)
	if d.lockPtr == 0 || int(d.lockCur) < need {
		return
	}
	buf := unsafe.Slice(*(**byte)(unsafe.Pointer(&d.lockPtr)), need)
	p := &d.yuv
	p.y, p.u, p.v = buf[:ySize], buf[ySize:], buf[ySize+1:]
	p.yStride, p.uvStride, p.uvStep = d.stride, d.stride, 2
	p.w, p.h, p.full = d.w, d.h, false
	rtcYUVToRGBA(frames.back(d.w, d.h), p)
	p.y, p.u, p.v = nil, nil, nil
	frames.publish()
	d.decoded = true
}

func (d *rtcMFDecoder) Close() {
	if d.mft != 0 {
		rtcCOM(d.mft, rtcMFTProcessMessage, 0 /* COMMAND_FLUSH */, 0)
	}
	rtcCOMRelease(&d.out)
	rtcCOMRelease(&d.outSample)
	rtcCOMRelease(&d.mft)
}
