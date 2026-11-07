package herdr

// Opus encoding for the Mac's sound on the phone (origin c37f69b0): the
// bridge page sends the system loopback as a stereo Opus track at up to
// 128 kbit/s (electron/iab-rtc-bridge.ts OPUS_MAX_BITRATE). The native app
// encodes with the OS: AudioToolbox's AudioConverter on macOS, which has
// encoded Opus since macOS 13 (sl_opus_darwin.go). Elsewhere there is no
// encoder, and a session that asked for sound goes on silent, as origin's
// does where the loopback can't be had.

// SlOpusRate and SlOpusChannels are the track's format: 48 kHz stereo.
const (
	SlOpusRate     = 48000
	SlOpusChannels = 2
	// SlOpusFrame is one packet's length in sample frames (20 ms).
	SlOpusFrame = 960
	// SlOpusBitrate is OPUS_MAX_BITRATE.
	SlOpusBitrate = 128_000
)

// SlOpus encodes interleaved 48 kHz stereo float32 PCM into 20 ms packets.
type SlOpus interface {
	// Encode takes any number of sample frames (len(pcm)/2) and returns
	// the packets they completed, oldest first.
	Encode(pcm []float32) ([][]byte, error)
	Close()
}

// slNewOpus makes an encoder, nil where the OS has none.
var slNewOpus func(bitrate int) (SlOpus, error)

// SlNewOpus makes a stereo Opus encoder at bitrate bit/s.
func SlNewOpus(bitrate int) (SlOpus, error) {
	if slNewOpus == nil {
		return nil, errSlNoOpus
	}
	return slNewOpus(bitrate)
}

type slErr string

func (e slErr) Error() string { return string(e) }

const errSlNoOpus = slErr("no Opus encoder on this system")
