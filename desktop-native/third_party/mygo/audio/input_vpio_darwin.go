package audio

import (
	"fmt"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
)

// With VoiceProcessing, macOS records through the VoiceProcessingIO unit,
// the system's voice processing for calls (FaceTime's): acoustic echo
// cancellation, noise suppression and automatic gain control, as
// Chromium's getUserMedia gets from WebRTC. The unit is an input and an
// output together, and cancels what it plays: while it records, the
// output plays through it (a route), so that the app's own sounds are
// what it takes out of the microphone. Other apps' audio is left ducked
// as little as the system allows.

const (
	kAudioUnitTypeOutput            = 0x61756f75 // 'auou'
	kAudioUnitSubTypeVoiceProcessIO = 0x7670696f // 'vpio'
	kAudioUnitManufacturerApple     = 0x6170706c // 'appl'

	kAudioUnitScopeGlobal = 0
	kAudioUnitScopeInput  = 1
	kAudioUnitScopeOutput = 2

	kAudioUnitPropertyStreamFormat                    = 8
	kAudioUnitPropertyMaximumFramesPerSlice           = 14
	kAudioUnitPropertySetRenderCallback               = 23
	kAudioOutputUnitPropertyEnableIO                  = 2003
	kAudioOutputUnitPropertySetInputCallback          = 2005
	kAUVoiceIOPropertyBypassVoiceProcessing           = 2100
	kAUVoiceIOPropertyVoiceProcessingEnableAGC        = 2101
	kAUVoiceIOPropertyOtherAudioDuckingConfig         = 2108
	kAUVoiceIOOtherAudioDuckingLevelMin               = 10
	kAudioUnitRenderActionOutputIsSilence             = 1 << 4
	kAudioFormatFlagIsPacked                          = 1 << 3
	kAudioFormatFlagIsNonInterleaved                  = 1 << 5
	vpioMaxFrames                                     = 4096
	vpioBusOutput, vpioBusInput                uint32 = 0, 1
)

type audioComponentDescription struct {
	componentType, componentSubType, componentManufacturer, componentFlags, componentFlagsMask uint32
}

type audioBuffer struct {
	channels, size uint32
	data           unsafe.Pointer
}

type audioBufferList struct {
	n   uint32
	buf audioBuffer // only one, for mono
}

type auRenderCallbackStruct struct {
	proc, refCon uintptr
}

type auDuckingConfig struct {
	advanced bool
	_        [3]byte
	level    uint32
}

var (
	vpioLoad sync.Once
	vpioErr  error

	audioComponentFindNext        func(c uintptr, desc *audioComponentDescription) uintptr
	audioComponentInstanceNew     func(c uintptr, out *uintptr) int32
	audioComponentInstanceDispose func(u uintptr) int32
	audioUnitSetProperty          func(u uintptr, id, scope, element uint32, data unsafe.Pointer, size uint32) int32
	audioUnitInitialize           func(u uintptr) int32
	audioUnitUninitialize         func(u uintptr) int32
	audioOutputUnitStart          func(u uintptr) int32
	audioOutputUnitStop           func(u uintptr) int32
	audioUnitRender               func(u uintptr, flags *uint32, ts unsafe.Pointer, bus, frames uint32, data *audioBufferList) int32

	vpioInputCallback, vpioRenderCallback uintptr
	vpioUnits                             sync.Map // id -> *vpioInput
	vpioNextID                            atomic.Uintptr
)

type vpioInput struct {
	id       uintptr
	unit     uintptr
	mu       sync.Mutex
	stopped  bool
	onFrames func([]float32)
	buf      []float32
	list     audioBufferList
	ring     atomic.Pointer[ringDevice]
}

func loadVPIO() error {
	vpioLoad.Do(func() {
		lib, err := purego.Dlopen("/System/Library/Frameworks/AudioToolbox.framework/AudioToolbox", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			vpioErr = err
			return
		}
		purego.RegisterLibFunc(&audioComponentFindNext, lib, "AudioComponentFindNext")
		purego.RegisterLibFunc(&audioComponentInstanceNew, lib, "AudioComponentInstanceNew")
		purego.RegisterLibFunc(&audioComponentInstanceDispose, lib, "AudioComponentInstanceDispose")
		purego.RegisterLibFunc(&audioUnitSetProperty, lib, "AudioUnitSetProperty")
		purego.RegisterLibFunc(&audioUnitInitialize, lib, "AudioUnitInitialize")
		purego.RegisterLibFunc(&audioUnitUninitialize, lib, "AudioUnitUninitialize")
		purego.RegisterLibFunc(&audioOutputUnitStart, lib, "AudioOutputUnitStart")
		purego.RegisterLibFunc(&audioOutputUnitStop, lib, "AudioOutputUnitStop")
		purego.RegisterLibFunc(&audioUnitRender, lib, "AudioUnitRender")
		// The input element has frames: they are rendered out of it.
		vpioInputCallback = purego.NewCallback(func(ref uintptr, flags *uint32, ts unsafe.Pointer, bus, frames uintptr, data unsafe.Pointer) uintptr {
			v, ok := vpioUnits.Load(ref)
			if !ok {
				return 0
			}
			in := v.(*vpioInput)
			in.mu.Lock()
			defer in.mu.Unlock()
			n := int(uint32(frames))
			if in.stopped || n <= 0 || n > len(in.buf) {
				return 0
			}
			in.list = audioBufferList{n: 1, buf: audioBuffer{channels: 1, size: uint32(n * 4), data: unsafe.Pointer(&in.buf[0])}}
			if st := audioUnitRender(in.unit, flags, ts, vpioBusInput, uint32(n), &in.list); st != 0 {
				return uintptr(uint32(st))
			}
			in.onFrames(in.buf[:in.list.buf.size/4])
			return 0
		})
		// The output element wants frames: the app's playback, routed to
		// it, or silence.
		vpioRenderCallback = purego.NewCallback(func(ref uintptr, flags *uint32, ts unsafe.Pointer, bus, frames uintptr, data unsafe.Pointer) uintptr {
			list := (*audioBufferList)(data)
			if list == nil || list.n == 0 {
				return 0
			}
			bufs := unsafe.Slice(&list.buf, list.n)
			v, ok := vpioUnits.Load(ref)
			var ring *ringDevice
			if ok {
				ring = v.(*vpioInput).ring.Load()
			}
			if ring == nil || list.n != 1 {
				for _, b := range bufs {
					if b.data != nil {
						clear(unsafe.Slice((*byte)(b.data), b.size))
					}
				}
				*flags |= kAudioUnitRenderActionOutputIsSilence
				return 0
			}
			b := bufs[0]
			ring.pull(unsafe.Slice((*float32)(b.data), b.size/4))
			return 0
		})
	})
	return vpioErr
}

// openVPIO starts recording through VoiceProcessingIO, mono float32 at
// rate.
func openVPIO(rate int, onFrames func([]float32)) (func(), Processing, error) {
	if err := loadAudioToolbox(); err != nil {
		return nil, Processing{}, err
	}
	if err := loadVPIO(); err != nil {
		return nil, Processing{}, err
	}
	desc := audioComponentDescription{componentType: kAudioUnitTypeOutput, componentSubType: kAudioUnitSubTypeVoiceProcessIO, componentManufacturer: kAudioUnitManufacturerApple}
	comp := audioComponentFindNext(0, &desc)
	if comp == 0 {
		return nil, Processing{}, fmt.Errorf("audio: no VoiceProcessingIO unit")
	}
	in := &vpioInput{id: vpioNextID.Add(1), onFrames: onFrames, buf: make([]float32, vpioMaxFrames)}
	if st := audioComponentInstanceNew(comp, &in.unit); st != 0 || in.unit == 0 {
		return nil, Processing{}, fmt.Errorf("audio: AudioComponentInstanceNew(VoiceProcessingIO) failed (OSStatus %d)", st)
	}
	fail := func(what string, st int32) (func(), Processing, error) {
		vpioUnits.Delete(in.id)
		audioUnitUninitialize(in.unit)
		audioComponentInstanceDispose(in.unit)
		return nil, Processing{}, fmt.Errorf("audio: VoiceProcessingIO %s failed (OSStatus %d)", what, st)
	}
	set := func(id, scope, element uint32, p unsafe.Pointer, size uintptr) int32 {
		return audioUnitSetProperty(in.unit, id, scope, element, p, uint32(size))
	}
	one := uint32(1)
	if st := set(kAudioOutputUnitPropertyEnableIO, kAudioUnitScopeInput, vpioBusInput, unsafe.Pointer(&one), 4); st != 0 {
		return fail("EnableIO(input)", st)
	}
	if st := set(kAudioOutputUnitPropertyEnableIO, kAudioUnitScopeOutput, vpioBusOutput, unsafe.Pointer(&one), 4); st != 0 {
		return fail("EnableIO(output)", st)
	}
	// What the input element gives: mono float32 at rate.
	inFmt := audioStreamBasicDescription{
		sampleRate: float64(rate), formatID: kAudioFormatLinearPCM, formatFlags: kAudioFormatFlagIsFloat | kAudioFormatFlagIsPacked,
		bytesPerPacket: 4, framesPerPacket: 1, bytesPerFrame: 4, channelsPerFrame: 1, bitsPerChannel: 32,
	}
	if st := set(kAudioUnitPropertyStreamFormat, kAudioUnitScopeOutput, vpioBusInput, unsafe.Pointer(&inFmt), unsafe.Sizeof(inFmt)); st != 0 {
		return fail("StreamFormat(input)", st)
	}
	// What the output element takes: the mixer's interleaved stereo.
	outFmt := audioStreamBasicDescription{
		sampleRate: sampleRate, formatID: kAudioFormatLinearPCM, formatFlags: kAudioFormatFlagIsFloat | kAudioFormatFlagIsPacked,
		bytesPerPacket: channels * 4, framesPerPacket: 1, bytesPerFrame: channels * 4, channelsPerFrame: channels, bitsPerChannel: 32,
	}
	if st := set(kAudioUnitPropertyStreamFormat, kAudioUnitScopeInput, vpioBusOutput, unsafe.Pointer(&outFmt), unsafe.Sizeof(outFmt)); st != 0 {
		return fail("StreamFormat(output)", st)
	}
	maxFrames := uint32(vpioMaxFrames)
	set(kAudioUnitPropertyMaximumFramesPerSlice, kAudioUnitScopeGlobal, 0, unsafe.Pointer(&maxFrames), 4)
	vpioUnits.Store(in.id, in)
	cb := auRenderCallbackStruct{proc: vpioInputCallback, refCon: in.id}
	if st := set(kAudioOutputUnitPropertySetInputCallback, kAudioUnitScopeGlobal, vpioBusInput, unsafe.Pointer(&cb), unsafe.Sizeof(cb)); st != 0 {
		return fail("SetInputCallback", st)
	}
	rcb := auRenderCallbackStruct{proc: vpioRenderCallback, refCon: in.id}
	if st := set(kAudioUnitPropertySetRenderCallback, kAudioUnitScopeInput, vpioBusOutput, unsafe.Pointer(&rcb), unsafe.Sizeof(rcb)); st != 0 {
		return fail("SetRenderCallback", st)
	}
	// Voice processing on, with its gain control (getUserMedia's
	// autoGainControl).
	zero := uint32(0)
	set(kAUVoiceIOPropertyBypassVoiceProcessing, kAudioUnitScopeGlobal, vpioBusInput, unsafe.Pointer(&zero), 4)
	agc := set(kAUVoiceIOPropertyVoiceProcessingEnableAGC, kAudioUnitScopeGlobal, vpioBusInput, unsafe.Pointer(&one), 4) == 0
	// Other apps' audio ducked as little as it can be (macOS 14 and
	// later; Chromium does the same).
	duck := auDuckingConfig{level: kAUVoiceIOOtherAudioDuckingLevelMin}
	set(kAUVoiceIOPropertyOtherAudioDuckingConfig, kAudioUnitScopeGlobal, 0, unsafe.Pointer(&duck), unsafe.Sizeof(duck))
	if st := audioUnitInitialize(in.unit); st != 0 {
		return fail("AudioUnitInitialize", st)
	}
	if st := audioOutputUnitStart(in.unit); st != 0 {
		return fail("AudioOutputUnitStart", st)
	}
	setOutputRoute(func(ahead time.Duration) (device, int, error) {
		d := newRingDevice(ahead)
		if old := in.ring.Swap(d); old != nil {
			old.close()
		}
		return d, ringFrames, nil
	})
	stop := func() {
		setOutputRoute(nil)
		if r := in.ring.Swap(nil); r != nil {
			r.close()
		}
		in.mu.Lock()
		in.stopped = true
		in.mu.Unlock()
		audioOutputUnitStop(in.unit)
		audioUnitUninitialize(in.unit)
		audioComponentInstanceDispose(in.unit)
		vpioUnits.Delete(in.id)
	}
	return stop, Processing{EchoCancellation: true, NoiseSuppression: true, AutoGainControl: agc}, nil
}
