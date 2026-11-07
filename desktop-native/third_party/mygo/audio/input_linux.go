//go:build linux && (amd64 || arm64)

package audio

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
)

// Linux records through PulseAudio's simple API (which PipeWire serves as
// well) from the default source, or else ALSA's default capture device,
// as mono float32 at the rate asked for. Reads block, on the input's own
// goroutine, 10 ms at a time. Sandboxes (Flatpak portals) refuse the
// device by failing to open it, reported as ErrMicrophoneDenied when
// PulseAudio says access was denied.

const (
	paStreamRecord       = 2
	paErrAccess          = 1 // PA_ERR_ACCESS
	sndPcmStreamCapture  = 1
	linuxInputLatencyUs  = 100000
	linuxInputFramesPerS = 100 // reads per second
)

var (
	paInLoad     sync.Once
	paSimpleRead func(s uintptr, data unsafe.Pointer, bytes uintptr, err *int32) int32

	alsaInLoad  sync.Once
	sndPcmReadi func(pcm uintptr, buf unsafe.Pointer, frames uintptr) int
)

func openInputDevice(rate int, voice bool, onFrames func([]float32)) (func(), Processing, error) {
	frames := max(64, rate/linuxInputFramesPerS)
	var proc Processing
	source, cleanup := "", func() {}
	if voice {
		src, sink, p, unload, err := openEchoCancel()
		if err != nil {
			noteVoiceErr(err)
		} else {
			source, proc, cleanup = src, p, unload
			if sink != "" {
				setOutputRoute(func(ahead time.Duration) (device, int, error) {
					d, err := openPulse(ahead, sink)
					return d, linuxFrames, err
				})
				cleanup = func() {
					// Back on the default sink before the echo-cancel one
					// goes.
					setOutputRoute(nil)
					time.Sleep(50 * time.Millisecond)
					unload()
				}
			}
		}
	}
	read, closeDev, perr := openPulseInput(rate, frames, source)
	if perr != nil && source != "" {
		cleanup()
		noteVoiceErr(perr)
		source, proc, cleanup = "", Processing{}, func() {}
		read, closeDev, perr = openPulseInput(rate, frames, "")
	}
	if perr != nil {
		if errors.Is(perr, ErrMicrophoneDenied) {
			return nil, Processing{}, perr
		}
		var aerr error
		read, closeDev, aerr = openALSAInput(rate)
		if aerr != nil {
			return nil, Processing{}, errors.Join(perr, aerr)
		}
	}
	var stopping atomic.Bool
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer closeDev()
		buf := make([]float32, frames)
		for !stopping.Load() {
			if err := read(buf); err != nil {
				return
			}
			if !stopping.Load() {
				onFrames(buf)
			}
		}
	}()
	return func() {
		stopping.Store(true)
		<-done
		cleanup()
	}, proc, nil
}

func openPulseInput(rate, frames int, source string) (func([]float32) error, func(), error) {
	openPulseLib := func() error {
		// Loads pa_simple_new and the rest, as playing does.
		pulseLoad.Do(func() {
			lib, err := purego.Dlopen("libpulse-simple.so.0", purego.RTLD_NOW|purego.RTLD_GLOBAL)
			if err != nil {
				pulseErr = err
				return
			}
			purego.RegisterLibFunc(&paSimpleNew, lib, "pa_simple_new")
			purego.RegisterLibFunc(&paSimpleWrite, lib, "pa_simple_write")
			purego.RegisterLibFunc(&paSimpleFree, lib, "pa_simple_free")
			purego.RegisterLibFunc(&paStrerror, lib, "pa_strerror")
		})
		if pulseErr != nil {
			return pulseErr
		}
		paInLoad.Do(func() {
			lib, err := purego.Dlopen("libpulse-simple.so.0", purego.RTLD_NOW|purego.RTLD_GLOBAL)
			if err == nil {
				purego.RegisterLibFunc(&paSimpleRead, lib, "pa_simple_read")
			}
		})
		if paSimpleRead == nil {
			return errors.New("audio: PulseAudio: pa_simple_read missing")
		}
		return nil
	}
	if err := openPulseLib(); err != nil {
		return nil, nil, err
	}
	spec := paSampleSpec{format: paSampleFloat32LE, rate: uint32(rate), channels: 1}
	// Delivered 10 ms at a time.
	attr := paBufferAttr{
		maxLength: ^uint32(0),
		tLength:   ^uint32(0),
		preBuf:    ^uint32(0),
		minReq:    ^uint32(0),
		fragSize:  uint32(frames * 4),
	}
	var code int32
	name := appName()
	var dev *byte
	if source != "" {
		dev = cstr(source)
	}
	s := paSimpleNew(nil, cstr(name), paStreamRecord, dev, cstr(name+" input"), &spec, nil, unsafe.Pointer(&attr), &code)
	if s == 0 {
		if code == paErrAccess {
			return nil, nil, ErrMicrophoneDenied
		}
		return nil, nil, fmt.Errorf("audio: PulseAudio: %s", paStrerror(code))
	}
	read := func(buf []float32) error {
		var code int32
		if paSimpleRead(s, unsafe.Pointer(&buf[0]), uintptr(len(buf)*4), &code) < 0 {
			return fmt.Errorf("audio: PulseAudio: %s", paStrerror(code))
		}
		return nil
	}
	return read, func() { paSimpleFree(s) }, nil
}

func openALSAInput(rate int) (func([]float32) error, func(), error) {
	alsaLoad.Do(func() {
		lib, err := purego.Dlopen("libasound.so.2", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			alsaErr = err
			return
		}
		purego.RegisterLibFunc(&sndPcmOpen, lib, "snd_pcm_open")
		purego.RegisterLibFunc(&sndPcmSetParams, lib, "snd_pcm_set_params")
		purego.RegisterLibFunc(&sndPcmWritei, lib, "snd_pcm_writei")
		purego.RegisterLibFunc(&sndPcmRecover, lib, "snd_pcm_recover")
		purego.RegisterLibFunc(&sndPcmClose, lib, "snd_pcm_close")
		purego.RegisterLibFunc(&sndStrerror, lib, "snd_strerror")
	})
	if alsaErr != nil {
		return nil, nil, alsaErr
	}
	alsaInLoad.Do(func() {
		lib, err := purego.Dlopen("libasound.so.2", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err == nil {
			purego.RegisterLibFunc(&sndPcmReadi, lib, "snd_pcm_readi")
		}
	})
	if sndPcmReadi == nil {
		return nil, nil, errors.New("audio: ALSA: snd_pcm_readi missing")
	}
	var pcm uintptr
	if e := sndPcmOpen(&pcm, cstr("default"), sndPcmStreamCapture, 0); e < 0 {
		if e == -13 { // -EACCES
			return nil, nil, ErrMicrophoneDenied
		}
		return nil, nil, fmt.Errorf("audio: ALSA: %s", sndStrerror(e))
	}
	if e := sndPcmSetParams(pcm, sndPcmFormatFloatLE, sndPcmAccessRWInterleaved, 1, uint32(rate), 1, linuxInputLatencyUs); e < 0 {
		sndPcmClose(pcm)
		return nil, nil, fmt.Errorf("audio: ALSA: %s", sndStrerror(e))
	}
	read := func(buf []float32) error {
		for off := 0; off < len(buf); {
			n := sndPcmReadi(pcm, unsafe.Pointer(&buf[off]), uintptr(len(buf)-off))
			if n < 0 {
				// An overrun, recovered from by preparing the device again.
				if e := sndPcmRecover(pcm, int32(n), 1); e < 0 {
					return fmt.Errorf("audio: ALSA: %s", sndStrerror(e))
				}
				continue
			}
			off += n
		}
		return nil
	}
	return read, func() { sndPcmClose(pcm) }, nil
}

func microphoneAccess() string { return MicrophoneGranted }

func requestMicrophoneAccess(done func(bool)) { go done(true) }
