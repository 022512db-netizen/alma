//go:build windows

package app

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"github.com/egoist/mygo/audio"
)

// On Windows WAV plays with mygo's decoder; AAC in .m4a and MP3 are decoded
// by Media Foundation's source reader (mfreadwrite.dll, which every
// Windows 10/11 has, N editions without the Media Feature Pack aside) to
// float PCM in memory, through syscall and COM vtables (no cgo).
func vcOpen(path string) (*audio.Player, error) {
	b, err := os.ReadFile(path) // read whole: a voice note is small, and no file stays open
	if err != nil {
		return nil, err
	}
	if d, _, err := audio.NewDecoder(bytes.NewReader(b)); err == nil {
		return audio.NewPlayer(d), nil
	}
	s, err := vcMFDecode(path)
	if err != nil {
		return nil, err
	}
	return s.NewPlayer(), nil
}

func vcCanPlay(ext string) bool {
	return ext == ".wav" || vcLoadMF() == nil
}

type vcGUID struct {
	d1     uint32
	d2, d3 uint16
	d4     [8]byte
}

var (
	vcMFMTMajorType  = vcGUID{0x48eba18e, 0xf8c9, 0x4687, [8]byte{0xbf, 0x11, 0x0a, 0x74, 0xc9, 0xf9, 0x6a, 0x8f}}
	vcMFMTSubtype    = vcGUID{0xf7e34c9a, 0x42e8, 0x4714, [8]byte{0xb7, 0x4b, 0xcb, 0x29, 0xd7, 0x2c, 0x35, 0xe5}}
	vcMFMTChannels   = vcGUID{0x37e48bf5, 0x645e, 0x4c5b, [8]byte{0x89, 0xde, 0xad, 0xa9, 0xe2, 0x9b, 0x69, 0x6a}}
	vcMFMTSampleRate = vcGUID{0x5faeeae7, 0x0290, 0x4c31, [8]byte{0x9e, 0x8a, 0xc5, 0x34, 0xf6, 0x8d, 0x9d, 0xba}}
	vcMFAudio        = vcGUID{0x73647561, 0x0000, 0x0010, [8]byte{0x80, 0x00, 0x00, 0xaa, 0x00, 0x38, 0x9b, 0x71}}
	vcMFFloat        = vcGUID{0x00000003, 0x0000, 0x0010, [8]byte{0x80, 0x00, 0x00, 0xaa, 0x00, 0x38, 0x9b, 0x71}}
)

// vtable slots: IUnknown, IMFAttributes, IMFSourceReader, IMFSample,
// IMFMediaBuffer.
const (
	vcRelease = 2

	vcAttrGetUINT32 = 7
	vcAttrSetGUID   = 24

	vcReaderSetStreamSelection  = 4
	vcReaderGetCurrentMediaType = 6
	vcReaderSetCurrentMediaType = 7
	vcReaderReadSample          = 9

	vcSampleToContiguous = 41

	vcBufLock   = 3
	vcBufUnlock = 4

	vcFirstAudio = 0xfffffffd // MF_SOURCE_READER_FIRST_AUDIO_STREAM
	vcAllStreams = 0xfffffffe // MF_SOURCE_READER_ALL_STREAMS

	vcEndOfStream = 0x2  // MF_SOURCE_READERF_ENDOFSTREAM
	vcReadError   = 0x1  // MF_SOURCE_READERF_ERROR
	vcTypeChanged = 0x20 // MF_SOURCE_READERF_CURRENTMEDIATYPECHANGED

	vcMaxFrames = 48000 * 60 * 30 // half an hour at 48 kHz
)

var vcMF struct {
	once                 sync.Once
	err                  error
	coInit, coUninit     *syscall.LazyProc
	mfCreateMediaType    *syscall.LazyProc
	mfCreateReaderForURL *syscall.LazyProc
}

func vcLoadMF() error {
	vcMF.once.Do(func() {
		ole := syscall.NewLazyDLL("ole32.dll")
		mf, rw := syscall.NewLazyDLL("mfplat.dll"), syscall.NewLazyDLL("mfreadwrite.dll")
		v := &vcMF
		v.coInit, v.coUninit = ole.NewProc("CoInitializeEx"), ole.NewProc("CoUninitialize")
		v.mfCreateMediaType = mf.NewProc("MFCreateMediaType")
		v.mfCreateReaderForURL = rw.NewProc("MFCreateSourceReaderFromURL")
		startup := mf.NewProc("MFStartup")
		for _, p := range []*syscall.LazyProc{v.coInit, v.coUninit, v.mfCreateMediaType, v.mfCreateReaderForURL, startup} {
			if err := p.Find(); err != nil {
				v.err = err
				return
			}
		}
		if hr, _, _ := startup.Call(0x20070 /* MF_VERSION */, 0); uint32(hr) != 0 {
			v.err = fmt.Errorf("MFStartup: %#x", uint32(hr))
		}
	})
	return vcMF.err
}

func vcPtr(p uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&p)) }

// vcCOM calls method i of the COM object obj.
func vcCOM(obj uintptr, i int, args ...uintptr) uint32 {
	vtbl := *(*uintptr)(vcPtr(obj))
	fn := *(*uintptr)(unsafe.Add(vcPtr(vtbl), uintptr(i)*unsafe.Sizeof(uintptr(0))))
	var a [8]uintptr
	a[0] = obj
	n := copy(a[1:], args)
	r, _, _ := syscall.SyscallN(fn, a[:n+1]...)
	return uint32(r)
}

func vcCOMRelease(p *uintptr) {
	if *p != 0 {
		vcCOM(*p, vcRelease)
		*p = 0
	}
}

// vcMFDecode decodes the audio file at path into memory as float PCM.
func vcMFDecode(path string) (*audio.Sound, error) {
	if err := vcLoadMF(); err != nil {
		return nil, err
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if hr, _, _ := vcMF.coInit.Call(0, 0 /* COINIT_MULTITHREADED */); uint32(hr) <= 1 { // S_OK, S_FALSE
		defer vcMF.coUninit.Call()
	}
	wpath, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	var reader, mt, cur, sample, buf uintptr
	defer func() {
		vcCOMRelease(&buf)
		vcCOMRelease(&sample)
		vcCOMRelease(&cur)
		vcCOMRelease(&mt)
		vcCOMRelease(&reader)
	}()
	if hr, _, _ := vcMF.mfCreateReaderForURL.Call(uintptr(unsafe.Pointer(wpath)), 0, uintptr(unsafe.Pointer(&reader))); uint32(hr) != 0 {
		return nil, fmt.Errorf("MFCreateSourceReaderFromURL: %#x", uint32(hr))
	}
	vcCOM(reader, vcReaderSetStreamSelection, vcAllStreams, 0)
	if hr := vcCOM(reader, vcReaderSetStreamSelection, vcFirstAudio, 1); hr != 0 {
		return nil, fmt.Errorf("no audio stream: %#x", hr)
	}
	if hr, _, _ := vcMF.mfCreateMediaType.Call(uintptr(unsafe.Pointer(&mt))); uint32(hr) != 0 {
		return nil, fmt.Errorf("MFCreateMediaType: %#x", uint32(hr))
	}
	vcCOM(mt, vcAttrSetGUID, uintptr(unsafe.Pointer(&vcMFMTMajorType)), uintptr(unsafe.Pointer(&vcMFAudio)))
	vcCOM(mt, vcAttrSetGUID, uintptr(unsafe.Pointer(&vcMFMTSubtype)), uintptr(unsafe.Pointer(&vcMFFloat)))
	if hr := vcCOM(reader, vcReaderSetCurrentMediaType, vcFirstAudio, 0, mt); hr != 0 {
		return nil, fmt.Errorf("SetCurrentMediaType: %#x", hr)
	}
	var channels, rate uint32
	format := func() error {
		vcCOMRelease(&cur)
		if hr := vcCOM(reader, vcReaderGetCurrentMediaType, vcFirstAudio, uintptr(unsafe.Pointer(&cur))); hr != 0 {
			return fmt.Errorf("GetCurrentMediaType: %#x", hr)
		}
		vcCOM(cur, vcAttrGetUINT32, uintptr(unsafe.Pointer(&vcMFMTChannels)), uintptr(unsafe.Pointer(&channels)))
		vcCOM(cur, vcAttrGetUINT32, uintptr(unsafe.Pointer(&vcMFMTSampleRate)), uintptr(unsafe.Pointer(&rate)))
		if channels == 0 || rate == 0 {
			return errors.New("audio: no PCM format")
		}
		return nil
	}
	if err := format(); err != nil {
		return nil, err
	}
	var pcm []float32
	for {
		var stream, flags uint32
		var ts int64
		if hr := vcCOM(reader, vcReaderReadSample, vcFirstAudio, 0,
			uintptr(unsafe.Pointer(&stream)), uintptr(unsafe.Pointer(&flags)),
			uintptr(unsafe.Pointer(&ts)), uintptr(unsafe.Pointer(&sample))); hr != 0 {
			return nil, fmt.Errorf("ReadSample: %#x", hr)
		}
		if flags&vcReadError != 0 {
			return nil, errors.New("audio: decode error")
		}
		// The AAC decoder settles its output format (an implicit HE-AAC
		// guess undone) with the first sample.
		if flags&vcTypeChanged != 0 && len(pcm) == 0 {
			if err := format(); err != nil {
				return nil, err
			}
		}
		if sample != 0 {
			if hr := vcCOM(sample, vcSampleToContiguous, uintptr(unsafe.Pointer(&buf))); hr == 0 {
				var p uintptr
				var maxLen, curLen uint32
				if vcCOM(buf, vcBufLock, uintptr(unsafe.Pointer(&p)), uintptr(unsafe.Pointer(&maxLen)), uintptr(unsafe.Pointer(&curLen))) == 0 {
					if n := int(curLen / 4); n > 0 && p != 0 {
						pcm = append(pcm, unsafe.Slice((*float32)(vcPtr(p)), n)...)
					}
					vcCOM(buf, vcBufUnlock)
				}
				vcCOMRelease(&buf)
			}
			vcCOMRelease(&sample)
		}
		if flags&vcEndOfStream != 0 || len(pcm) > vcMaxFrames*int(channels) {
			break
		}
	}
	if len(pcm) == 0 {
		return nil, errors.New("audio: empty")
	}
	pcm = pcm[:len(pcm)/int(channels)*int(channels)]
	return audio.NewSound(int(rate), int(channels), pcm), nil
}
