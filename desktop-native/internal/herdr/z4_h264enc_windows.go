//go:build windows

package herdr

// H.264 encoding with Media Foundation's H.264 encoder MFT (mfh264enc.dll,
// in every Windows 10/11 but the N editions without the Media Feature
// Pack), through syscall and COM vtables (no cgo): NV12 samples go in,
// Annex B access units come out of the same call (the MFT is synchronous;
// low-latency mode, no B-frames). ICodecAPI sets the rate control, the
// bitrate as it changes, and forces key frames.

import (
	"errors"
	"fmt"
	"image"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var (
	z4CLSIDMSH264Enc   = rtcGUID{0x6ca50344, 0x051a, 0x4ded, [8]byte{0x97, 0x79, 0xa4, 0x33, 0x05, 0x16, 0x5e, 0x35}}
	z4IIDICodecAPI     = rtcGUID{0x901db4c7, 0x31ce, 0x41a2, [8]byte{0x85, 0xdc, 0x8f, 0xa0, 0xbf, 0x41, 0xb8, 0xda}}
	z4MFMTAvgBitrate   = rtcGUID{0x20332624, 0xfb0d, 0x4d9e, [8]byte{0xbd, 0x0d, 0xcb, 0xf6, 0x78, 0x6c, 0x10, 0x2e}}
	z4MFMTFrameRate    = rtcGUID{0xc459a2e8, 0x3d2c, 0x4e44, [8]byte{0xb1, 0x32, 0xfe, 0xe5, 0x15, 0x6c, 0x7b, 0xb0}}
	z4MFMTInterlace    = rtcGUID{0xe2724bb8, 0xe676, 0x4806, [8]byte{0xb4, 0xb2, 0xa8, 0xd6, 0xef, 0xb4, 0x4c, 0xcd}}
	z4MFMTProfile      = rtcGUID{0xad76a80b, 0x2d5c, 0x4e0b, [8]byte{0xb3, 0x75, 0x64, 0xe5, 0x20, 0x13, 0x70, 0x36}}
	z4MFMTPixelAspect  = rtcGUID{0xc6376a1e, 0x8d0a, 0x4027, [8]byte{0xbe, 0x45, 0x6d, 0x9a, 0x0a, 0xd3, 0x9b, 0xb6}}
	z4MFMTSeqHeader    = rtcGUID{0x3c036de7, 0x3ad0, 0x4c9e, [8]byte{0x92, 0x16, 0xee, 0x6d, 0x6a, 0xc2, 0x1c, 0xb3}}
	z4APIRateControl   = rtcGUID{0x1c0608e9, 0x370c, 0x4710, [8]byte{0x8a, 0x58, 0xcb, 0x61, 0x81, 0xc4, 0x24, 0x23}}
	z4APIMeanBitRate   = rtcGUID{0xf7222374, 0x2144, 0x4815, [8]byte{0xb5, 0x50, 0xa3, 0x7f, 0x8e, 0x12, 0xee, 0x52}}
	z4APIForceKeyFrame = rtcGUID{0x398c1b98, 0x8353, 0x475a, [8]byte{0x9e, 0xf2, 0x8f, 0x26, 0x5d, 0x26, 0x03, 0x45}}
	z4APIGOPSize       = rtcGUID{0x95f31b26, 0x95a4, 0x41aa, [8]byte{0x93, 0x03, 0x24, 0x6a, 0x7f, 0xc6, 0xee, 0xf1}}
	z4APIBFrames       = rtcGUID{0x8d390aac, 0xdc5c, 0x4200, [8]byte{0xb5, 0x7f, 0x81, 0x4d, 0x04, 0xba, 0xba, 0xb2}}
)

// vtable slots beyond rtc_mf_windows.go's.
const (
	z4QueryInterface   = 0
	z4AttrGetAllocBlob = 16
	z4AttrSetUINT64    = 22
	z4CodecAPISetValue = 9
)

var z4Ole32CoTaskMemFree = syscall.NewLazyDLL("ole32.dll").NewProc("CoTaskMemFree")

// z4Variant is a VARIANT holding a VT_UI4.
type z4Variant struct {
	vt  uint16
	_   [3]uint16
	val uint32
	_   uint32
	_   uintptr
}

var z4MFProbe struct {
	once sync.Once
	ok   bool
}

func init() {
	z4NewH264 = z4NewMFE
	z4H264Profiles = func() []string {
		z4MFProbe.once.Do(func() {
			if e, err := z4NewMFE(64, 64, "high", 500_000, func([]byte, bool) {}); err == nil {
				z4MFProbe.ok = true
				e.Close()
			}
		})
		if !z4MFProbe.ok {
			return nil
		}
		return []string{"high", "main", "baseline"}
	}
}

type z4MFEncoder struct {
	mu       sync.Mutex
	mft, api uintptr
	w, h     int
	out      Z4H264Out
	seq      []byte // SPS/PPS from the output type, for an IDR without them

	tmp, inBuf, smpl uintptr
	outSample, outB  uintptr
	info             rtcMFOutInfo
	odb              rtcMFOutData
	status           uint32
	lockPtr          uintptr
	lockMax, lockCur uint32
	blob             uintptr
	blobLen          uint32
	variant          z4Variant
	keyDone          bool
}

func z4NewMFE(w, h int, profile string, bps int, out Z4H264Out) (Z4H264, error) {
	if err := rtcLoadMF(); err != nil {
		return nil, err
	}
	if w <= 0 || h <= 0 || w%2 != 0 || h%2 != 0 {
		return nil, fmt.Errorf("H.264 encoder: bad size %dx%d", w, h)
	}
	v := &rtcMF
	e := &z4MFEncoder{w: w, h: h, out: out}
	if hr, _, _ := v.coCreateInstance.Call(uintptr(unsafe.Pointer(&z4CLSIDMSH264Enc)), 0, 1, /* CLSCTX_INPROC_SERVER */
		uintptr(unsafe.Pointer(&rtcIIDIMFTransform)), uintptr(unsafe.Pointer(&e.mft))); uint32(hr) != 0 {
		return nil, fmt.Errorf("H.264 encoder MFT: %#x", uint32(hr))
	}
	if rtcCOM(e.mft, z4QueryInterface, uintptr(unsafe.Pointer(&z4IIDICodecAPI)), uintptr(unsafe.Pointer(&e.api))) != 0 {
		e.api = 0
	}
	// Rate control and GOP go in before the media types.
	e.setAPI(&z4APIRateControl, 0) // eAVEncCommonRateControlMode_CBR
	e.setAPI(&z4APIBFrames, 0)
	e.setAPI(&z4APIGOPSize, 600)
	if rtcCOM(e.mft, rtcMFTGetAttributes, uintptr(unsafe.Pointer(&e.tmp))) == 0 && e.tmp != 0 {
		rtcCOM(e.tmp, rtcAttrSetUINT32, uintptr(unsafe.Pointer(&rtcMFLowLatency)), 1)
		rtcCOMRelease(&e.tmp)
	}
	prof := map[string]uintptr{"high": 100, "main": 77, "baseline": 66}[profile]
	if prof == 0 {
		prof = 66
	}
	size := uintptr(uint64(w)<<32 | uint64(h))
	rate := uintptr(uint64(30)<<32 | 1)
	// The output type first, as the encoder wants.
	if err := e.setType(rtcMFTSetOutputType, func(t uintptr) {
		rtcCOM(t, rtcAttrSetGUID, uintptr(unsafe.Pointer(&rtcMFMTSubtype)), uintptr(unsafe.Pointer(&rtcMFH264)))
		rtcCOM(t, rtcAttrSetUINT32, uintptr(unsafe.Pointer(&z4MFMTAvgBitrate)), uintptr(max(bps, 100_000)))
		rtcCOM(t, rtcAttrSetUINT32, uintptr(unsafe.Pointer(&z4MFMTProfile)), prof)
		rtcCOM(t, z4AttrSetUINT64, uintptr(unsafe.Pointer(&rtcMFMTFrameSize)), size)
		rtcCOM(t, z4AttrSetUINT64, uintptr(unsafe.Pointer(&z4MFMTFrameRate)), rate)
		rtcCOM(t, z4AttrSetUINT64, uintptr(unsafe.Pointer(&z4MFMTPixelAspect)), uintptr(uint64(1)<<32|1))
		rtcCOM(t, rtcAttrSetUINT32, uintptr(unsafe.Pointer(&z4MFMTInterlace)), 2 /* progressive */)
	}); err != nil {
		e.Close()
		return nil, err
	}
	if err := e.setType(rtcMFTSetInputType, func(t uintptr) {
		rtcCOM(t, rtcAttrSetGUID, uintptr(unsafe.Pointer(&rtcMFMTSubtype)), uintptr(unsafe.Pointer(&rtcMFNV12)))
		rtcCOM(t, z4AttrSetUINT64, uintptr(unsafe.Pointer(&rtcMFMTFrameSize)), size)
		rtcCOM(t, z4AttrSetUINT64, uintptr(unsafe.Pointer(&z4MFMTFrameRate)), rate)
		rtcCOM(t, z4AttrSetUINT64, uintptr(unsafe.Pointer(&z4MFMTPixelAspect)), uintptr(uint64(1)<<32|1))
		rtcCOM(t, rtcAttrSetUINT32, uintptr(unsafe.Pointer(&z4MFMTInterlace)), 2)
	}); err != nil {
		e.Close()
		return nil, err
	}
	e.SetBitrate(bps)
	// The sequence header, for an IDR that comes without its SPS/PPS.
	if rtcCOM(e.mft, rtcMFTGetOutputCurrentType, 0, uintptr(unsafe.Pointer(&e.tmp))) == 0 && e.tmp != 0 {
		if rtcCOM(e.tmp, z4AttrGetAllocBlob, uintptr(unsafe.Pointer(&z4MFMTSeqHeader)), uintptr(unsafe.Pointer(&e.blob)), uintptr(unsafe.Pointer(&e.blobLen))) == 0 && e.blob != 0 {
			e.seq = append([]byte(nil), unsafe.Slice((*byte)(rtcCPtr(e.blob)), e.blobLen)...)
			z4CoTaskMemFree(e.blob)
			e.blob = 0
		}
		rtcCOMRelease(&e.tmp)
	}
	rtcCOM(e.mft, rtcMFTProcessMessage, 0x10000000 /* NOTIFY_BEGIN_STREAMING */, 0)
	rtcCOM(e.mft, rtcMFTProcessMessage, 0x10000003 /* NOTIFY_START_OF_STREAM */, 0)
	return e, nil
}

func z4CoTaskMemFree(p uintptr) {
	z4Ole32CoTaskMemFree.Call(p)
}

// setType makes a video media type, lets fill set its attributes and
// sets it with the MFT method slot.
func (e *z4MFEncoder) setType(slot int, fill func(t uintptr)) error {
	if hr, _, _ := rtcMF.mfCreateMediaType.Call(uintptr(unsafe.Pointer(&e.tmp))); uint32(hr) != 0 {
		return fmt.Errorf("MFCreateMediaType: %#x", uint32(hr))
	}
	defer rtcCOMRelease(&e.tmp)
	rtcCOM(e.tmp, rtcAttrSetGUID, uintptr(unsafe.Pointer(&rtcMFMTMajorType)), uintptr(unsafe.Pointer(&rtcMFVideo)))
	fill(e.tmp)
	if hr := rtcCOM(e.mft, slot, 0, e.tmp, 0); hr != 0 {
		return fmt.Errorf("H.264 encoder: set media type (%d): %#x", slot, hr)
	}
	return nil
}

func (e *z4MFEncoder) setAPI(key *rtcGUID, val uint32) bool {
	if e.api == 0 {
		return false
	}
	e.variant = z4Variant{vt: 19 /* VT_UI4 */, val: val}
	return rtcCOM(e.api, z4CodecAPISetValue, uintptr(unsafe.Pointer(key)), uintptr(unsafe.Pointer(&e.variant))) == 0
}

func (e *z4MFEncoder) SetBitrate(bps int) {
	if bps <= 0 {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.mft != 0 {
		e.setAPI(&z4APIMeanBitRate, uint32(bps))
	}
}

func (e *z4MFEncoder) Encode(img *image.RGBA, ts time.Duration, key bool) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.mft == 0 {
		return errors.New("H.264 encoder: closed")
	}
	if img.Rect.Dx() < e.w || img.Rect.Dy() < e.h {
		return fmt.Errorf("H.264 encoder: picture %v smaller than %dx%d", img.Rect, e.w, e.h)
	}
	if key {
		e.setAPI(&z4APIForceKeyFrame, 1)
	}
	n := e.w*e.h + e.w*(e.h/2)
	if hr, _, _ := rtcMF.mfCreateMemoryBuffer.Call(uintptr(n), uintptr(unsafe.Pointer(&e.inBuf))); uint32(hr) != 0 {
		return fmt.Errorf("MFCreateMemoryBuffer: %#x", uint32(hr))
	}
	defer rtcCOMRelease(&e.inBuf)
	if hr := rtcCOM(e.inBuf, rtcBufLock, uintptr(unsafe.Pointer(&e.lockPtr)), 0, 0); hr != 0 {
		return fmt.Errorf("IMFMediaBuffer.Lock: %#x", hr)
	}
	buf := unsafe.Slice((*byte)(rtcCPtr(e.lockPtr)), n)
	ySize := e.w * e.h
	z4ToYUV(img, e.w, e.h, buf[:ySize], e.w, buf[ySize:], buf[ySize+1:], e.w, 2)
	rtcCOM(e.inBuf, rtcBufUnlock)
	rtcCOM(e.inBuf, rtcBufSetLength, uintptr(n))
	if hr, _, _ := rtcMF.mfCreateSample.Call(uintptr(unsafe.Pointer(&e.smpl))); uint32(hr) != 0 {
		return fmt.Errorf("MFCreateSample: %#x", uint32(hr))
	}
	defer rtcCOMRelease(&e.smpl)
	rtcCOM(e.smpl, rtcSampleAddBuffer, e.inBuf)
	rtcCOM(e.smpl, rtcSampleSetTime, uintptr(ts/100))
	rtcCOM(e.smpl, rtcSampleSetDuration, 333333)
	hr := rtcCOM(e.mft, rtcMFTProcessInput, 0, e.smpl, 0)
	if hr == rtcMFNotAccepting {
		if err := e.drain(); err != nil {
			return err
		}
		hr = rtcCOM(e.mft, rtcMFTProcessInput, 0, e.smpl, 0)
	}
	if hr != 0 {
		return fmt.Errorf("ProcessInput: %#x", hr)
	}
	return e.drain()
}

// drain takes every access unit the MFT has ready.
func (e *z4MFEncoder) drain() error {
	for {
		if e.outSample == 0 {
			if rtcCOM(e.mft, rtcMFTGetOutputStreamInfo, 0, uintptr(unsafe.Pointer(&e.info))) != 0 || e.info.size == 0 {
				e.info.size = uint32(e.w * e.h * 3 / 2)
			}
			if hr, _, _ := rtcMF.mfCreateMemoryBuffer.Call(uintptr(e.info.size), uintptr(unsafe.Pointer(&e.outB))); uint32(hr) != 0 {
				return fmt.Errorf("MFCreateMemoryBuffer: %#x", uint32(hr))
			}
			if hr, _, _ := rtcMF.mfCreateSample.Call(uintptr(unsafe.Pointer(&e.outSample))); uint32(hr) != 0 {
				rtcCOMRelease(&e.outB)
				return fmt.Errorf("MFCreateSample: %#x", uint32(hr))
			}
			rtcCOM(e.outSample, rtcSampleAddBuffer, e.outB)
		}
		rtcCOM(e.outB, rtcBufSetLength, 0)
		e.odb = rtcMFOutData{sample: e.outSample}
		hr := rtcCOM(e.mft, rtcMFTProcessOutput, 0, 1, uintptr(unsafe.Pointer(&e.odb)), uintptr(unsafe.Pointer(&e.status)))
		rtcCOMRelease(&e.odb.events)
		switch {
		case hr == rtcMFNeedMoreInput:
			return nil
		case hr == rtcMFStreamChange:
			rtcCOMRelease(&e.outB)
			rtcCOMRelease(&e.outSample)
		case hr != 0:
			return fmt.Errorf("ProcessOutput: %#x", hr)
		default:
			e.emit()
		}
	}
}

func (e *z4MFEncoder) emit() {
	if rtcCOM(e.outB, rtcBufLock, uintptr(unsafe.Pointer(&e.lockPtr)), uintptr(unsafe.Pointer(&e.lockMax)), uintptr(unsafe.Pointer(&e.lockCur))) != 0 {
		return
	}
	var au []byte
	if e.lockPtr != 0 && e.lockCur > 0 {
		au = append(au, unsafe.Slice((*byte)(rtcCPtr(e.lockPtr)), e.lockCur)...)
	}
	rtcCOM(e.outB, rtcBufUnlock)
	if len(au) == 0 {
		return
	}
	key := z4IsIDR(au)
	if key && !z4HasSPS(au) && len(e.seq) > 0 {
		au = append(append([]byte(nil), e.seq...), au...)
	}
	e.out(au, key)
}

func (e *z4MFEncoder) Close() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.mft != 0 {
		rtcCOM(e.mft, rtcMFTProcessMessage, 0 /* COMMAND_FLUSH */, 0)
	}
	rtcCOMRelease(&e.outB)
	rtcCOMRelease(&e.outSample)
	rtcCOMRelease(&e.api)
	rtcCOMRelease(&e.mft)
}
