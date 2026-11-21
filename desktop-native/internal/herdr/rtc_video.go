package herdr

// The frames of a remote screen's or simulator's WebRTC video, decoded
// here: origin's renderer plays the video in a <video> element; the
// native client decodes the H.264 it negotiates (rtc_peer.go) into
// three reused RGBA buffers, which the view shows through a ui.Bitmap
// it updates in place. The decoders are cgo-free: VideoToolbox through
// purego on macOS (rtc_vt_darwin.go), Media Foundation's H.264 MFT
// through COM on Windows (rtc_mf_windows.go), libavcodec through purego
// on Linux (rtc_av_linux.go). Where none loads the client never asks for
// video and shows the socket's JPEG stills, as origin does without WebRTC.

import (
	"bytes"
	"errors"
	"image"
	"sync"
	"sync/atomic"
)

// rtcDecoder decodes H.264 access units (Annex B) into frames.
type rtcDecoder interface {
	// Decode decodes one access unit; a frame it makes is written to
	// frames. errRTCNeedKey: nothing decodes until a keyframe comes.
	Decode(au []byte, frames *rtcFrames) error
	Close()
}

var errRTCNeedKey = errors.New("waiting for a keyframe")

// rtcNewDecoder makes a decoder, or is nil where there is none.
var rtcNewDecoder func() (rtcDecoder, error)

// RTCVideoSupported tells whether this build can show WebRTC video.
func RTCVideoSupported() bool { return rtcNewDecoder != nil && rtcDecoderUsable() }

var (
	rtcUsableOnce sync.Once
	rtcUsable     bool
)

func rtcDecoderUsable() bool {
	rtcUsableOnce.Do(func() {
		if d, err := rtcNewDecoder(); err == nil {
			rtcUsable = true
			d.Close()
		}
	})
	return rtcUsable
}

// rtcFrames is a triple buffer: the decoder writes one, one waits to be
// shown and one is shown (a ui.Bitmap holds it without a copy until its
// next Update), so a frame costs no allocation once the size is steady.
type rtcFrames struct {
	mu                    sync.Mutex
	bufs                  [3]*image.RGBA
	shown, ready, writing int
	seq                   uint64
}

func newRTCFrames() *rtcFrames { return &rtcFrames{shown: -1, ready: -1, writing: -1} }

// back is the buffer to decode a w×h frame into.
func (f *rtcFrames) back(w, h int) *image.RGBA {
	f.mu.Lock()
	defer f.mu.Unlock()
	i := 0
	for i == f.shown || i == f.ready {
		i++
	}
	if b := f.bufs[i]; b == nil || b.Rect.Dx() != w || b.Rect.Dy() != h {
		f.bufs[i] = image.NewRGBA(image.Rect(0, 0, w, h))
	}
	f.writing = i
	return f.bufs[i]
}

// publish makes the buffer back gave the next to show.
func (f *rtcFrames) publish() {
	f.mu.Lock()
	if f.writing >= 0 {
		f.ready, f.writing = f.writing, -1
		f.seq++
	}
	f.mu.Unlock()
}

// take is the newest frame and its number; the one it returns stays
// untouched until the next take. nil before the first frame.
func (f *rtcFrames) take() (*image.RGBA, uint64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.ready >= 0 {
		f.shown, f.ready = f.ready, -1
	}
	if f.shown < 0 {
		return nil, 0
	}
	return f.bufs[f.shown], f.seq
}

// count is the number of frames published.
func (f *rtcFrames) count() uint64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.seq
}

// rtcNALs calls fn with each NAL unit of an Annex B stream, without its
// start code.
func rtcNALs(au []byte, fn func(nal []byte)) {
	start := -1
	for i := 0; i+2 < len(au); {
		if au[i] == 0 && au[i+1] == 0 && au[i+2] == 1 {
			if start >= 0 {
				end := i
				for end > start && au[end-1] == 0 {
					end--
				}
				if end > start {
					fn(au[start:end])
				}
			}
			i += 3
			start = i
			continue
		}
		i++
	}
	if start >= 0 && start < len(au) {
		fn(au[start:])
	} else if start < 0 && len(au) > 0 {
		fn(au)
	}
}

// rtcAU is an access unit split for a decoder: its parameter sets and its
// other NAL units in AVCC form (4-byte big-endian lengths).
type rtcAU struct {
	vps      []byte // H.265 only
	sps, pps []byte
	avcc     []byte
	key      bool
}

// split fills u from au, reusing its buffer.
func (u *rtcAU) split(au []byte) {
	u.sps, u.pps, u.key = nil, nil, false
	u.avcc = u.avcc[:0]
	rtcNALs(au, func(nal []byte) {
		switch nal[0] & 0x1f {
		case 7:
			u.sps = nal
		case 8:
			u.pps = nal
		case 9: // access unit delimiter
		default:
			if nal[0]&0x1f == 5 {
				u.key = true
			}
			n := len(nal)
			u.avcc = append(u.avcc, byte(n>>24), byte(n>>16), byte(n>>8), byte(n))
			u.avcc = append(u.avcc, nal...)
		}
	})
}

// splitHEVC is split for H.265: VPS, SPS and PPS apart, delimiters
// dropped.
func (u *rtcAU) splitHEVC(au []byte) {
	u.vps, u.sps, u.pps, u.key = nil, nil, nil, false
	u.avcc = u.avcc[:0]
	rtcNALs(au, func(nal []byte) {
		if len(nal) < 2 {
			return
		}
		switch t := z4HEVCType(nal); t {
		case 32:
			u.vps = nal
		case 33:
			u.sps = nal
		case 34:
			u.pps = nal
		case 35: // access unit delimiter
		default:
			if t >= 16 && t <= 21 {
				u.key = true
			}
			n := len(nal)
			u.avcc = append(u.avcc, byte(n>>24), byte(n>>16), byte(n>>8), byte(n))
			u.avcc = append(u.avcc, nal...)
		}
	})
}

// rtcNewHEVCDecoder makes an H.265 decoder (the HEVC 4:4:4 a Mac host
// sends a Mac viewer), nil where there is none.
var rtcNewHEVCDecoder func() (rtcDecoder, error)

// rtcHEVCDecodes tells whether this machine plays HEVC 4:4:4 live (nil: no).
var rtcHEVCDecodes func() bool

// rtcHEVCBroken is set once an H.265 stream failed to play here: from then
// on this process asks for H.264.
var rtcHEVCBroken atomic.Bool

// rtcHEVC444Supported tells whether to ask a host for HEVC 4:4:4.
func rtcHEVC444Supported() bool {
	return rtcNewHEVCDecoder != nil && rtcHEVCDecodes != nil && !rtcHEVCBroken.Load() && rtcHEVCDecodes()
}

// rtcSameParams tells whether the parameter sets are the ones held.
func rtcSameParams(sps, pps, heldSPS, heldPPS []byte) bool {
	return bytes.Equal(sps, heldSPS) && bytes.Equal(pps, heldPPS)
}
