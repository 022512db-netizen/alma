package audio

import (
	"errors"
	"math"
	"sync"
)

// Input records from the system's default microphone:
//
//	in, err := audio.OpenInput(audio.InputOptions{}, func(samples []float32) {
//		// mono, in [-1, 1], at in.SampleRate(); samples is reused
//	})
//	...
//	in.Close()
//
// On macOS the app needs NSMicrophoneUsageDescription in its Info.plist,
// and the user's permission: MicrophoneAccess tells whether it was given,
// RequestMicrophoneAccess asks for it. Elsewhere the system decides when
// the input opens, and OpenInput returns ErrMicrophoneDenied when it was
// refused.
type Input struct {
	rate int
	proc Processing

	mu     sync.Mutex
	closed bool
	stop   func()
}

// InputOptions configure an input.
type InputOptions struct {
	// SampleRate is the rate asked for, 48000 when 0. The system converts
	// to it.
	SampleRate int
	// VoiceProcessing records through the system's voice processing, as
	// calls do: echo cancellation, which takes what the app plays out of
	// what it records, with the noise suppression and gain control that
	// come with it. macOS uses the VoiceProcessingIO unit, Windows the
	// Voice Capture DSP or else a communications stream with the system's
	// echo cancellation, Linux a PulseAudio (or PipeWire) echo-cancel
	// source. Where there is none, the input is a plain one: Processing
	// tells which stages ran.
	VoiceProcessing bool
}

// Processing tells which voice processing stages the system applied to
// an input's samples.
type Processing struct {
	EchoCancellation bool
	NoiseSuppression bool
	AutoGainControl  bool
}

var (
	// ErrMicrophoneDenied is returned when the user or a policy refused
	// the app the microphone.
	ErrMicrophoneDenied = errors.New("audio: microphone access denied")
	// ErrNoInput is returned when there is no microphone to record from.
	ErrNoInput = errors.New("audio: no audio input")
	// ErrInputUnsupported is returned where recording is not supported.
	ErrInputUnsupported = errors.New("audio: no audio input on this platform")
)

// Microphone access, as MicrophoneAccess reports it.
const (
	MicrophoneGranted       = "granted"
	MicrophoneDenied        = "denied"
	MicrophoneRestricted    = "restricted"
	MicrophoneNotDetermined = "not-determined"
)

// OpenInput starts recording from the default input. onFrames is called
// on the input's own thread, every few milliseconds, with the samples
// recorded since: it should copy what it keeps and return quickly.
func OpenInput(opts InputOptions, onFrames func(samples []float32)) (*Input, error) {
	rate := opts.SampleRate
	if rate <= 0 {
		rate = sampleRate
	}
	in := &Input{rate: rate}
	if opts.VoiceProcessing {
		noteVoiceErr(nil)
	}
	stop, proc, err := openInputDevice(rate, opts.VoiceProcessing, func(samples []float32) {
		if len(samples) > 0 {
			onFrames(samples)
		}
	})
	if err != nil {
		return nil, err
	}
	in.stop, in.proc = stop, proc
	return in, nil
}

// voiceErr is why the latest input asked for voice processing went
// without it, for tests and debugging.
var (
	voiceErrMu sync.Mutex
	voiceErr   error
)

func noteVoiceErr(err error) {
	voiceErrMu.Lock()
	voiceErr = err
	voiceErrMu.Unlock()
}

// VoiceProcessingError returns why the latest input opened with
// VoiceProcessing went without some of it (as Processing tells), or nil.
func VoiceProcessingError() error {
	voiceErrMu.Lock()
	defer voiceErrMu.Unlock()
	return voiceErr
}

// SampleRate returns the rate of the samples given to onFrames.
func (in *Input) SampleRate() int { return in.rate }

// Processing returns the voice processing the system applies to the
// input, all false for a plain one.
func (in *Input) Processing() Processing { return in.proc }

// Close stops recording. onFrames is not called once it returned.
func (in *Input) Close() {
	in.mu.Lock()
	defer in.mu.Unlock()
	if in.closed {
		return
	}
	in.closed = true
	in.stop()
}

// MicrophoneAccess tells whether the app may record: MicrophoneGranted,
// MicrophoneDenied, MicrophoneRestricted or MicrophoneNotDetermined. It is
// MicrophoneGranted where the system does not ask the user up front.
func MicrophoneAccess() string { return microphoneAccess() }

// RequestMicrophoneAccess asks the user for the microphone where the
// system does, and calls done, on some goroutine, with the answer. It
// answers at once when the user already did.
func RequestMicrophoneAccess(done func(granted bool)) { requestMicrophoneAccess(done) }

// Level returns the loudness of samples in [0, 1]: their RMS and peak,
// mixed as meters do.
func Level(samples []float32) float32 {
	if len(samples) == 0 {
		return 0
	}
	var sum, peak float64
	for _, s := range samples {
		v := float64(s)
		sum += v * v
		peak = max(peak, math.Abs(v))
	}
	rms := math.Sqrt(sum / float64(len(samples)))
	return float32(min(1, rms*0.7+peak*0.3))
}
