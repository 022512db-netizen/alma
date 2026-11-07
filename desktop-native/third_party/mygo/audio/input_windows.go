//go:build windows && (amd64 || arm64)

package audio

import (
	"errors"
	"fmt"
	"runtime"
	"sync/atomic"
	"unsafe"
)

// Windows records through WASAPI in shared mode on the default input
// (eCapture), as mono float32 at the rate asked for, which WASAPI
// converts to. Every call runs on the input's own thread, locked, in
// COM's multithreaded apartment. Windows asks the user for the microphone
// itself; when Settings > Privacy > Microphone refuses it, activating the
// device fails with E_ACCESSDENIED.
//
// With VoiceProcessing, the input is the Voice Capture DSP's
// (input_voice_windows.go), on the default devices. Without it, the
// stream is a communications one, which is what Windows applies its
// voice effects to (the endpoint's acoustic echo cancellation, noise
// suppression and gain control, as the driver or Windows ships them);
// Windows 11 22H2 and later say which effects those are, and turn on
// ones that are off. That is second because Windows turns other apps
// down while a communications stream runs, which Chromium doesn't do,
// and SetDuckingPreference only keeps the stream itself from being
// turned down. Without echo cancellation either way, the input is a
// plain one.

var iidIAudioCaptureClient = guid{0xc8adbd64, 0xe71e, 0x48a0, [8]byte{0xa4, 0xde, 0x18, 0x5c, 0x39, 0x5c, 0xd3, 0x17}}

const (
	eCapture                = 1
	audclntBufferFlagSilent = 0x2
	hrAccessDenied          = 0x80070005
	hrNotFound              = 0x80070490
	speakerFrontCenter      = 0x4
)

type wasapiInput struct {
	enumerator, client, capture uintptr
	event                       uintptr
}

func openInputDevice(rate int, voice bool, onFrames func([]float32)) (func(), Processing, error) {
	if voice {
		// The Voice Capture DSP first: a communications stream makes
		// Windows turn other apps down while it runs (18 dB measured),
		// which Chromium doesn't do, and nothing a stream can set stops
		// that.
		stop, proc, derr := openVoiceDSP(rate, onFrames)
		if derr == nil {
			noteVoiceErr(nil)
			return stop, proc, nil
		}
		stop, proc, err := openWasapiInput(rate, true, onFrames)
		if err == nil && proc.EchoCancellation {
			noteVoiceErr(nil)
			return stop, proc, nil
		}
		if err == nil {
			stop()
			err = errors.New("audio: the input has no echo cancellation")
		}
		if errors.Is(err, ErrMicrophoneDenied) || errors.Is(err, ErrNoInput) {
			return nil, Processing{}, err
		}
		noteVoiceErr(fmt.Errorf("the Voice Capture DSP: %w; a communications stream: %w", derr, err))
	}
	return openWasapiInput(rate, false, onFrames)
}

func openWasapiInput(rate int, voice bool, onFrames func([]float32)) (func(), Processing, error) {
	opened := make(chan error, 1)
	var proc Processing
	var stopping atomic.Bool
	done := make(chan struct{})
	go func() {
		defer close(done)
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		if hr, _, _ := procCoInitializeEx.Call(0, coinitMultithreaded); failed(hr) {
			opened <- hresult("CoInitializeEx", hr)
			return
		}
		d := &wasapiInput{}
		defer d.close()
		var err error
		if proc, err = d.open(rate, voice); err != nil {
			opened <- err
			return
		}
		opened <- nil
		var buf []float32
		for !stopping.Load() {
			procWaitForSingleObject.Call(d.event, 100)
			for !stopping.Load() {
				var next uint32
				if hr := comCall(d.capture, 5, uintptr(unsafe.Pointer(&next))); failed(hr) || next == 0 {
					break
				}
				var p unsafe.Pointer
				var frames, flags uint32
				if hr := comCall(d.capture, 3, uintptr(unsafe.Pointer(&p)), uintptr(unsafe.Pointer(&frames)), uintptr(unsafe.Pointer(&flags)), 0, 0); failed(hr) {
					break
				}
				if frames > 0 {
					if cap(buf) < int(frames) {
						buf = make([]float32, frames)
					}
					buf = buf[:frames]
					if flags&audclntBufferFlagSilent == 0 && p != nil {
						copy(buf, unsafe.Slice((*float32)(p), frames))
					} else {
						clear(buf)
					}
				}
				comCall(d.capture, 4, uintptr(frames))
				if frames > 0 {
					onFrames(buf)
				}
			}
		}
	}()
	if err := <-opened; err != nil {
		<-done
		return nil, Processing{}, err
	}
	return func() {
		stopping.Store(true)
		<-done
	}, proc, nil
}

func (d *wasapiInput) open(rate int, voice bool) (Processing, error) {
	err := d.start(rate, voice)
	if err != nil || !voice {
		return Processing{}, err
	}
	return d.effects(), nil
}

func (d *wasapiInput) start(rate int, voice bool) error {
	if hr, _, _ := procCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidMMDeviceEnumerator)), 0, clsctxAll,
		uintptr(unsafe.Pointer(&iidIMMDeviceEnumerator)), uintptr(unsafe.Pointer(&d.enumerator))); failed(hr) {
		return hresult("CoCreateInstance(MMDeviceEnumerator)", hr)
	}
	var dev uintptr
	if hr := comCall(d.enumerator, 4, eCapture, eConsole, uintptr(unsafe.Pointer(&dev))); failed(hr) {
		if uint32(hr) == hrNotFound {
			return ErrNoInput
		}
		return hresult("GetDefaultAudioEndpoint(eCapture)", hr)
	}
	defer release(dev)
	if hr := comCall(dev, 3, uintptr(unsafe.Pointer(&iidIAudioClient)), clsctxAll, 0, uintptr(unsafe.Pointer(&d.client))); failed(hr) {
		if uint32(hr) == hrAccessDenied {
			return ErrMicrophoneDenied
		}
		return hresult("IMMDevice.Activate", hr)
	}
	if voice {
		if err := d.communications(); err != nil {
			return err
		}
	}
	f := waveFormatExtensible{
		formatTag:      waveFormatExtensibleTag,
		channels:       1,
		samplesPerSec:  uint32(rate),
		avgBytesPerSec: uint32(rate) * 4,
		blockAlign:     4,
		bitsPerSample:  32,
		size:           22,
		validBits:      32,
		channelMask:    speakerFrontCenter,
		subFormat:      ksDataFormatSubtypeFloat,
	}
	const duration = 200 * 10000 // 200 ms, in 100 ns
	flags := uintptr(audclntStreamFlagsEventCB | audclntStreamFlagsNoPersist | audclntStreamFlagsAutoConvert | audclntStreamFlagsSRCQuality)
	if hr := comCall(d.client, 3, audclntShareModeShared, flags, duration, 0, uintptr(unsafe.Pointer(&f)), 0); failed(hr) {
		if uint32(hr) == hrAccessDenied {
			return ErrMicrophoneDenied
		}
		return hresult("IAudioClient.Initialize", hr)
	}
	if hr := comCall(d.client, 14, uintptr(unsafe.Pointer(&iidIAudioCaptureClient)), uintptr(unsafe.Pointer(&d.capture))); failed(hr) {
		return hresult("IAudioClient.GetService", hr)
	}
	ev, _, err := procCreateEventW.Call(0, 0, 0, 0)
	if ev == 0 {
		return fmt.Errorf("audio: CreateEvent failed: %v", err)
	}
	d.event = ev
	if hr := comCall(d.client, 13, d.event); failed(hr) {
		return hresult("IAudioClient.SetEventHandle", hr)
	}
	if hr := comCall(d.client, 10); failed(hr) {
		return hresult("IAudioClient.Start", hr)
	}
	return nil
}

func (d *wasapiInput) close() {
	if d.client != 0 {
		comCall(d.client, 11)
	}
	release(d.capture)
	release(d.client)
	release(d.enumerator)
	d.capture, d.client, d.enumerator = 0, 0, 0
	if d.event != 0 {
		procCloseHandle.Call(d.event)
		d.event = 0
	}
}

func microphoneAccess() string { return MicrophoneGranted }

func requestMicrophoneAccess(done func(bool)) { go done(true) }
