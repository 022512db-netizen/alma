package audio

import (
	"fmt"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// macOS records through an input Audio Queue on the default input, as
// mono float32 at the rate asked for, which the queue converts to. Its
// callbacks run on the queue's own thread. The microphone permission is
// AVFoundation's (AVCaptureDevice), which the system asks the user for
// once, showing the app's NSMicrophoneUsageDescription.

const aqInputBuffers = 3

var (
	aqInLoad sync.Once
	aqInErr  error

	audioQueueNewInput func(format *audioStreamBasicDescription, callback uintptr, user uintptr, runLoop, runLoopMode uintptr, flags uint32, out *uintptr) int32

	aqInCallback uintptr
	aqInputs     sync.Map // queue -> *aqInput

	avLoad      sync.Once
	avMediaType objc.ID // AVMediaTypeAudio
)

type aqInput struct {
	q        uintptr
	mu       sync.Mutex
	stopped  bool
	onFrames func([]float32)
}

func loadAudioInput() error {
	if err := loadAudioToolbox(); err != nil {
		return err
	}
	aqInLoad.Do(func() {
		lib, err := purego.Dlopen("/System/Library/Frameworks/AudioToolbox.framework/AudioToolbox", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			aqInErr = err
			return
		}
		purego.RegisterLibFunc(&audioQueueNewInput, lib, "AudioQueueNewInput")
		// Called with each buffer the queue filled, which goes back to it.
		aqInCallback = purego.NewCallback(func(user, q uintptr, b *audioQueueBuffer, start, nDescs, descs uintptr) {
			v, ok := aqInputs.Load(q)
			if !ok {
				return
			}
			in := v.(*aqInput)
			in.mu.Lock()
			defer in.mu.Unlock()
			if in.stopped {
				return
			}
			if n := int(b.audioDataByteSize / 4); n > 0 {
				in.onFrames(unsafe.Slice((*float32)(b.audioData), n))
			}
			audioQueueEnqueueBuffer(q, b, 0, 0)
		})
	})
	return aqInErr
}

func openInputDevice(rate int, voice bool, onFrames func([]float32)) (func(), Processing, error) {
	if microphoneAccess() == MicrophoneDenied || microphoneAccess() == MicrophoneRestricted {
		return nil, Processing{}, ErrMicrophoneDenied
	}
	if voice {
		// The plain queue when the unit can't be had (no input device,
		// or an older system).
		stop, proc, err := openVPIO(rate, onFrames)
		if err == nil {
			return stop, proc, nil
		}
		noteVoiceErr(err)
	}
	stop, err := openAudioQueueInput(rate, onFrames)
	return stop, Processing{}, err
}

func openAudioQueueInput(rate int, onFrames func([]float32)) (func(), error) {
	if err := loadAudioInput(); err != nil {
		return nil, err
	}
	desc := audioStreamBasicDescription{
		sampleRate:       float64(rate),
		formatID:         kAudioFormatLinearPCM,
		formatFlags:      kAudioFormatFlagIsFloat | 8, // packed
		bytesPerPacket:   4,
		framesPerPacket:  1,
		bytesPerFrame:    4,
		channelsPerFrame: 1,
		bitsPerChannel:   32,
	}
	in := &aqInput{onFrames: onFrames}
	if st := audioQueueNewInput(&desc, aqInCallback, 0, 0, 0, 0, &in.q); st != 0 {
		return nil, fmt.Errorf("audio: AudioQueueNewInput failed (OSStatus %d)", st)
	}
	aqInputs.Store(in.q, in)
	fail := func(what string, st int32) (func(), error) {
		aqInputs.Delete(in.q)
		audioQueueDispose(in.q, true)
		return nil, fmt.Errorf("audio: %s failed (OSStatus %d)", what, st)
	}
	frames := max(64, rate/100) // per buffer: 10 ms
	for range aqInputBuffers {
		var b *audioQueueBuffer
		if st := audioQueueAllocateBuffer(in.q, uint32(frames*4), &b); st != 0 {
			return fail("AudioQueueAllocateBuffer", st)
		}
		if st := audioQueueEnqueueBuffer(in.q, b, 0, 0); st != 0 {
			return fail("AudioQueueEnqueueBuffer", st)
		}
	}
	if st := audioQueueStart(in.q, 0); st != 0 {
		return fail("AudioQueueStart", st)
	}
	return func() {
		in.mu.Lock()
		in.stopped = true
		in.mu.Unlock()
		audioQueueStop(in.q, true)
		audioQueueDispose(in.q, true)
		aqInputs.Delete(in.q)
	}, nil
}

func loadAVFoundation() objc.ID {
	avLoad.Do(func() {
		lib, err := purego.Dlopen("/System/Library/Frameworks/AVFoundation.framework/AVFoundation", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		p, err := purego.Dlsym(lib, "AVMediaTypeAudio")
		if err != nil || p == 0 {
			return
		}
		avMediaType = **(**objc.ID)(unsafe.Pointer(&p))
	})
	return avMediaType
}

func microphoneAccess() string {
	media := loadAVFoundation()
	if media == 0 {
		return MicrophoneGranted
	}
	status := objc.Send[int](objc.ID(objc.GetClass("AVCaptureDevice")), objc.RegisterName("authorizationStatusForMediaType:"), media)
	switch status {
	case 3:
		return MicrophoneGranted
	case 2:
		return MicrophoneDenied
	case 1:
		return MicrophoneRestricted
	}
	return MicrophoneNotDetermined
}

func requestMicrophoneAccess(done func(bool)) {
	switch microphoneAccess() {
	case MicrophoneGranted:
		go done(true)
		return
	case MicrophoneDenied, MicrophoneRestricted:
		go done(false)
		return
	}
	var once sync.Once
	blk := objc.NewBlock(func(_ objc.Block, granted bool) {
		once.Do(func() { go done(granted) })
	})
	objc.ID(objc.GetClass("AVCaptureDevice")).Send(objc.RegisterName("requestAccessForMediaType:completionHandler:"), loadAVFoundation(), uintptr(blk))
	blk.Release()
}
