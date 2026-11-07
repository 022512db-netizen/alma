package app

import (
	"encoding/binary"
	"errors"
	"math"
	"os/exec"
	"runtime"

	"github.com/egoist/mygo/audio"
)

// Speech input's audio: where it is recorded from (the microphone through
// mygo's audio.OpenInput; tests swap in a synthetic source), the level the
// SoundWave shows, and the WAV Whisper is given.

// spRate is the rate recorded at: the AudioContext's default, which the
// analyser in SpeechInputAction measures at and the recording decodes to.
const spRate = 48000

// spWhisperRate is what Whisper takes (WHISPER_SAMPLE_RATE).
const spWhisperRate = 16000

// spSource is a recording in progress.
type spSource interface{ Close() }

// spOpenSource starts recording mono float32 at spRate; onFrames runs on
// the source's own goroutine. Tests replace it.
var spOpenSource = func(onFrames func([]float32)) (spSource, error) {
	in, err := audio.OpenInput(audio.InputOptions{SampleRate: spRate, VoiceProcessing: true}, onFrames)
	if err != nil {
		return nil, err
	}
	return in, nil
}

// spMicAccess and spRequestMic are request-microphone-permission
// (main.ts): macOS asks the user; elsewhere access is granted up front.
var (
	spMicAccess  = audio.MicrophoneAccess
	spRequestMic = audio.RequestMicrophoneAccess
)

// spOpenMicSettings is open-microphone-settings: the system's microphone
// privacy page.
var spOpenMicSettings = func() {
	switch runtime.GOOS {
	case "darwin":
		openExternal("x-apple.systempreferences:com.apple.preference.security?Privacy_Microphone")
	case "windows":
		openExternal("ms-settings:privacy-microphone")
	case "linux":
		// GNOME's sound settings, where there are any.
		if p, err := exec.LookPath("gnome-control-center"); err == nil {
			_ = exec.Command(p, "sound").Start()
		}
	}
}

// spMicDenied reports whether err is the system refusing the microphone.
func spMicDenied(err error) bool { return errors.Is(err, audio.ErrMicrophoneDenied) }

// spLevelWindow is the analyser's fftSize: the samples one level reads.
const spLevelWindow = 256

// spLevel is calculateRMS + normalizeRMS over the latest samples, read as
// getByteTimeDomainData does (bytes around 128).
func spLevel(samples []float32) float32 {
	if len(samples) == 0 {
		return 0
	}
	var sum, peak float64
	for _, s := range samples {
		b := math.Floor(128 * (1 + float64(s)))
		b = min(255, max(0, b))
		v := (b - 128) / 128
		sum += v * v
		peak = max(peak, math.Abs(v))
	}
	rms := math.Sqrt(sum/float64(len(samples)))*0.7 + peak*0.3
	return float32(min(1, max(0.02, math.Pow(rms*15, 1.2))))
}

// spResample is resampleAudio (whisper-service.ts): linear interpolation.
func spResample(in []float32, from, to int) []float32 {
	if from == to || len(in) == 0 {
		return in
	}
	ratio := float64(from) / float64(to)
	n := int(math.Round(float64(len(in)) / ratio))
	out := make([]float32, n)
	for i := range out {
		src := float64(i) * ratio
		lo := int(math.Floor(src))
		hi := min(lo+1, len(in)-1)
		lo = min(lo, len(in)-1)
		t := float32(src - float64(lo))
		out[i] = in[lo]*(1-t) + in[hi]*t
	}
	return out
}

// spWAV encodes mono samples as a 16-bit PCM WAV, scaled as
// whisper-service.ts converts to Int16.
func spWAV(samples []float32, rate int) []byte {
	data := len(samples) * 2
	b := make([]byte, 44+data)
	copy(b[0:], "RIFF")
	binary.LittleEndian.PutUint32(b[4:], uint32(36+data))
	copy(b[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(b[16:], 16)
	binary.LittleEndian.PutUint16(b[20:], 1) // PCM
	binary.LittleEndian.PutUint16(b[22:], 1) // mono
	binary.LittleEndian.PutUint32(b[24:], uint32(rate))
	binary.LittleEndian.PutUint32(b[28:], uint32(rate*2))
	binary.LittleEndian.PutUint16(b[32:], 2)
	binary.LittleEndian.PutUint16(b[34:], 16)
	copy(b[36:], "data")
	binary.LittleEndian.PutUint32(b[40:], uint32(data))
	for i, s := range samples {
		s = min(1, max(-1, s))
		var v int16
		if s < 0 {
			v = int16(s * 32768)
		} else {
			v = int16(s * 32767)
		}
		binary.LittleEndian.PutUint16(b[44+i*2:], uint16(v))
	}
	return b
}
