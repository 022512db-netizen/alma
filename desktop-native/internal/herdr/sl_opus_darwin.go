//go:build darwin

package herdr

// Opus through AudioToolbox (purego, no cgo): an AudioConverter from
// interleaved float32 48 kHz stereo to kAudioFormatOpus, pulled one 20 ms
// packet at a time. The input callback is one purego callback for every
// encoder (they are a scarce resource); its user data is the encoder's id.

import (
	"fmt"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

// slASBD is AudioStreamBasicDescription.
type slASBD struct {
	SampleRate       float64
	FormatID         uint32
	FormatFlags      uint32
	BytesPerPacket   uint32
	FramesPerPacket  uint32
	BytesPerFrame    uint32
	ChannelsPerFrame uint32
	BitsPerChannel   uint32
	Reserved         uint32
}

// slABL1 is an AudioBufferList with one buffer.
type slABL1 struct {
	Number   uint32
	_        uint32
	Channels uint32
	Size     uint32
	Data     uintptr
}

// slPacketDesc is AudioStreamPacketDescription.
type slPacketDesc struct {
	StartOffset int64
	Variable    uint32
	Size        uint32
}

const (
	slFmtLPCM        = 0x6c70636d // 'lpcm'
	slFmtOpus        = 0x6f707573 // 'opus'
	slPropBitRate    = 0x62726174 // kAudioConverterEncodeBitRate 'brat'
	slPropMaxPacket  = 0x786f7073 // kAudioConverterPropertyMaximumOutputPacketSize 'xops'
	slNoMoreForNow   = 0x6e6f6d6f // our own "no input right now" status
	slOpusMaxPacket  = 1500
	slFloatPacked    = 1 | 8 // kAudioFormatFlagIsFloat | kAudioFormatFlagIsPacked
	slBytesPerFrameF = 4 * SlOpusChannels
)

var slAT struct {
	once sync.Once
	err  error

	newConv  func(src, dst *slASBD, out *uintptr) int32
	setProp  func(conv uintptr, id uint32, size uint32, data unsafe.Pointer) int32
	getProp  func(conv uintptr, id uint32, size *uint32, data unsafe.Pointer) int32
	fill     func(conv, proc, user uintptr, packets *uint32, abl *slABL1, descs *slPacketDesc) int32
	dispose  func(conv uintptr) int32
	callback uintptr

	mu   sync.Mutex
	live map[uintptr]*slATOpus
	next uintptr
}

func slLoadAT() error {
	slAT.once.Do(func() {
		lib, err := purego.Dlopen("/System/Library/Frameworks/AudioToolbox.framework/AudioToolbox", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			slAT.err = err
			return
		}
		for _, f := range []struct {
			fn   any
			name string
		}{
			{&slAT.newConv, "AudioConverterNew"},
			{&slAT.setProp, "AudioConverterSetProperty"},
			{&slAT.getProp, "AudioConverterGetProperty"},
			{&slAT.fill, "AudioConverterFillComplexBuffer"},
			{&slAT.dispose, "AudioConverterDispose"},
		} {
			p, err := purego.Dlsym(lib, f.name)
			if err != nil {
				slAT.err = err
				return
			}
			purego.RegisterFunc(f.fn, p)
		}
		slAT.live = map[uintptr]*slATOpus{}
		// (converter, *ioNumberDataPackets, *ioData, **outPacketDescs, userData)
		slAT.callback = purego.NewCallback(func(_ uintptr, packetsP, ablP, _ uintptr, user uintptr) uintptr {
			packets := (*uint32)(rtcCPtr(packetsP))
			slAT.mu.Lock()
			e := slAT.live[user]
			slAT.mu.Unlock()
			if e == nil {
				*packets = 0
				return slNoMoreForNow
			}
			return e.input(packets, (*slABL1)(rtcCPtr(ablP)))
		})
	})
	return slAT.err
}

func init() {
	slNewOpus = slNewATOpus
}

type slATOpus struct {
	id    uintptr
	conv  uintptr
	queue []float32 // interleaved frames not yet taken by the converter
	feed  []float32 // the slice the converter is reading (kept alive)
	out   []byte
	desc  slPacketDesc
	abl   slABL1
	count uint32
}

func slNewATOpus(bitrate int) (SlOpus, error) {
	if err := slLoadAT(); err != nil {
		return nil, err
	}
	src := slASBD{
		SampleRate: SlOpusRate, FormatID: slFmtLPCM, FormatFlags: slFloatPacked,
		BytesPerPacket: slBytesPerFrameF, FramesPerPacket: 1, BytesPerFrame: slBytesPerFrameF,
		ChannelsPerFrame: SlOpusChannels, BitsPerChannel: 32,
	}
	dst := slASBD{SampleRate: SlOpusRate, FormatID: slFmtOpus, FramesPerPacket: SlOpusFrame, ChannelsPerFrame: SlOpusChannels}
	e := &slATOpus{out: make([]byte, slOpusMaxPacket)}
	if st := slAT.newConv(&src, &dst, &e.conv); st != 0 || e.conv == 0 {
		return nil, fmt.Errorf("AudioConverterNew(opus): %d", st)
	}
	if bitrate > 0 {
		br := uint32(bitrate)
		if st := slAT.setProp(e.conv, slPropBitRate, 4, unsafe.Pointer(&br)); st != 0 {
			slAT.dispose(e.conv)
			return nil, fmt.Errorf("AudioConverter bitrate %d: %d", bitrate, st)
		}
	}
	var maxPkt uint32
	size := uint32(4)
	if slAT.getProp(e.conv, slPropMaxPacket, &size, unsafe.Pointer(&maxPkt)) == 0 && maxPkt > slOpusMaxPacket {
		e.out = make([]byte, maxPkt)
	}
	slAT.mu.Lock()
	slAT.next++
	e.id = slAT.next
	slAT.live[e.id] = e
	slAT.mu.Unlock()
	return e, nil
}

// input hands the converter whatever is queued (the converter's thread is
// the caller's: FillComplexBuffer runs it synchronously).
func (e *slATOpus) input(packets *uint32, abl *slABL1) uintptr {
	frames := len(e.queue) / SlOpusChannels
	if frames == 0 {
		*packets = 0
		return slNoMoreForNow
	}
	n := min(frames, int(*packets))
	if n <= 0 {
		n = frames
	}
	e.feed = e.queue[:n*SlOpusChannels]
	e.queue = e.queue[n*SlOpusChannels:]
	abl.Number = 1
	abl.Channels = SlOpusChannels
	abl.Size = uint32(n * slBytesPerFrameF)
	abl.Data = uintptr(unsafe.Pointer(&e.feed[0]))
	*packets = uint32(n)
	return 0
}

func (e *slATOpus) Encode(pcm []float32) ([][]byte, error) {
	if e.conv == 0 {
		return nil, slErr("opus encoder closed")
	}
	// The queue is a fresh copy each round: the converter may still hold
	// the previous feed slice until its next pull.
	q := make([]float32, 0, len(e.queue)+len(pcm))
	e.queue = append(append(q, e.queue...), pcm...)
	var pkts [][]byte
	for len(e.queue) >= SlOpusFrame*SlOpusChannels {
		e.count = 1
		e.abl = slABL1{Number: 1, Channels: SlOpusChannels, Size: uint32(len(e.out)), Data: uintptr(unsafe.Pointer(&e.out[0]))}
		e.desc = slPacketDesc{}
		st := slAT.fill(e.conv, slAT.callback, e.id, &e.count, &e.abl, &e.desc)
		if st != 0 && st != slNoMoreForNow {
			return pkts, fmt.Errorf("AudioConverterFillComplexBuffer: %d", st)
		}
		if e.count == 0 {
			if st == slNoMoreForNow {
				continue // primed, or holding a partial packet: feed more
			}
			break
		}
		off, n := int(e.desc.StartOffset), int(e.desc.Size)
		if n == 0 {
			n = int(e.abl.Size)
		}
		if off < 0 || n <= 0 || off+n > len(e.out) {
			continue
		}
		pkts = append(pkts, append([]byte(nil), e.out[off:off+n]...))
	}
	return pkts, nil
}

func (e *slATOpus) Close() {
	if e.conv == 0 {
		return
	}
	slAT.dispose(e.conv)
	e.conv = 0
	slAT.mu.Lock()
	delete(slAT.live, e.id)
	slAT.mu.Unlock()
}
