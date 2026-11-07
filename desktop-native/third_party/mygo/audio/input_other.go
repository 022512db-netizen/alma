//go:build !darwin && !(linux && (amd64 || arm64)) && !(windows && (amd64 || arm64))

package audio

// Recording is not supported here (the browser's getUserMedia, among
// others, is not wired up yet).

func openInputDevice(rate int, voice bool, onFrames func([]float32)) (func(), Processing, error) {
	return nil, Processing{}, ErrInputUnsupported
}

func microphoneAccess() string { return MicrophoneGranted }

func requestMicrophoneAccess(done func(bool)) { go done(true) }
