package cloudstt

import (
	"encoding/binary"
	"errors"
	"math"
)

// pcmAudio is wav.ts PcmAudio: a WAV's format and its sample data.
type pcmAudio struct {
	audioFormat   int // 1 = PCM, 3 = IEEE float
	channels      int
	sampleRate    uint32
	bitsPerSample int
	data          []byte
}

// errExoticWAV: a header Node reads with fractional or infinite arithmetic
// (a frame that is not whole bytes, no channels, a zero rate), which this
// port does not reproduce.
var errExoticWAV = errors.New("cloudstt: WAV only Node reads")

// asciiIs is buf.toString('ascii', ...) === s: Node's ascii decoding drops
// each byte's high bit.
func asciiIs(b []byte, s string) bool {
	if len(b) != len(s) {
		return false
	}
	for i := range b {
		if b[i]&0x7f != s[i] {
			return false
		}
	}
	return true
}

// parseWav is wav.ts parseWav.
func parseWav(buf []byte) (*pcmAudio, error) {
	if len(buf) < 12 || !asciiIs(buf[0:4], "RIFF") || !asciiIs(buf[8:12], "WAVE") {
		return nil, errors.New("not a WAV file")
	}
	var f *pcmAudio
	off := 12
	for off+8 <= len(buf) {
		id := buf[off : off+4]
		size := int(binary.LittleEndian.Uint32(buf[off+4:]))
		start := off + 8
		if asciiIs(id, "data") {
			if size == 0 || size == 0xffffffff || start+size > len(buf) {
				size = len(buf) - start
			}
			if f == nil {
				return nil, errors.New("WAV data before fmt")
			}
			bits := f.channels * f.bitsPerSample
			frame := 1
			if bits != 0 {
				if bits%8 != 0 {
					return nil, errExoticWAV
				}
				frame = bits / 8
			}
			size -= size % frame
			out := *f
			out.data = buf[start : start+size]
			return &out, nil
		}
		if asciiIs(id, "fmt ") && start+16 <= len(buf) {
			f = &pcmAudio{
				audioFormat:   int(binary.LittleEndian.Uint16(buf[start:])),
				channels:      int(binary.LittleEndian.Uint16(buf[start+2:])),
				sampleRate:    binary.LittleEndian.Uint32(buf[start+4:]),
				bitsPerSample: int(binary.LittleEndian.Uint16(buf[start+14:])),
			}
		}
		off = start + size + size%2
	}
	return nil, errors.New("WAV has no data chunk")
}

// encodeWav is wav.ts encodeWav: a canonical 44-byte header around data.
func encodeWav(a *pcmAudio) []byte {
	blockAlign := a.channels * a.bitsPerSample / 8
	out := make([]byte, 44+len(a.data))
	le := binary.LittleEndian
	copy(out[0:], "RIFF")
	le.PutUint32(out[4:], uint32(36+len(a.data)))
	copy(out[8:], "WAVE")
	copy(out[12:], "fmt ")
	le.PutUint32(out[16:], 16)
	le.PutUint16(out[20:], uint16(a.audioFormat))
	le.PutUint16(out[22:], uint16(a.channels))
	le.PutUint32(out[24:], a.sampleRate)
	le.PutUint32(out[28:], a.sampleRate*uint32(blockAlign))
	le.PutUint16(out[32:], uint16(blockAlign))
	le.PutUint16(out[34:], uint16(a.bitsPerSample))
	copy(out[36:], "data")
	le.PutUint32(out[40:], uint32(len(a.data)))
	copy(out[44:], a.data)
	return out
}

// pcm16ToWav is wav.ts pcm16ToWav (mono): an odd last byte is dropped.
func pcm16ToWav(pcm []byte, rate uint32) []byte {
	if len(pcm)%2 != 0 {
		pcm = pcm[:len(pcm)-1]
	}
	return encodeWav(&pcmAudio{audioFormat: 1, channels: 1, sampleRate: rate, bitsPerSample: 16, data: pcm})
}

// jsRound is Math.round: halves go up.
func jsRound(v float64) float64 { return math.Floor(v + 0.5) }

// pcm16Mono is wav.ts pcm16Mono: the channels averaged, then linear
// interpolation to rate to. No channels or a zero rate is errExoticWAV.
func pcm16Mono(pcm []byte, rate uint32, channels int, to uint32) ([]byte, error) {
	if channels == 0 || (rate == 0 && to != 0) {
		return nil, errExoticWAV
	}
	frames := len(pcm) / (2 * channels)
	mono := make([]float64, frames)
	for f := 0; f < frames; f++ {
		sum := 0.0
		for c := 0; c < channels; c++ {
			sum += float64(int16(binary.LittleEndian.Uint16(pcm[(f*channels+c)*2:])))
		}
		mono[f] = sum / float64(channels)
	}
	if rate == to {
		out := make([]byte, frames*2)
		for f := 0; f < frames; f++ {
			binary.LittleEndian.PutUint16(out[f*2:], uint16(int16(jsRound(mono[f]))))
		}
		return out, nil
	}
	n := int(math.Floor(float64(frames) * float64(to) / float64(rate)))
	out := make([]byte, n*2)
	for k := 0; k < n; k++ {
		pos := float64(k) * float64(rate) / float64(to)
		a := int(math.Floor(pos))
		b := a + 1
		if b > frames-1 {
			b = frames - 1
		}
		v := mono[a] + (mono[b]-mono[a])*(pos-float64(a))
		v = math.Max(-32768, math.Min(32767, jsRound(v)))
		binary.LittleEndian.PutUint16(out[k*2:], uint16(int16(v)))
	}
	return out, nil
}
