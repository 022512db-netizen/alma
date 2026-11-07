package audio

import (
	"errors"
	"sync"
	"sync/atomic"
	"time"
)

// A ringDevice is an output device that a system callback pulls from, as
// a voice processing unit's output does: write fills the ring, waiting
// while it is full, and pull drains it, playing silence when it runs dry.
type ringDevice struct {
	mu     sync.Mutex
	buf    []float32 // interleaved frames
	r, n   int       // where reading is, and the samples held
	space  chan struct{}
	closed atomic.Bool
}

var errRingClosed = errors.New("audio: the voice processing output closed")

// ringFrames is how many frames a ringDevice takes per write.
const ringFrames = 512

func newRingDevice(ahead time.Duration) *ringDevice {
	frames := max(2*ringFrames, int(int64(ahead)*sampleRate/int64(time.Second)))
	return &ringDevice{buf: make([]float32, frames*channels), space: make(chan struct{}, 1)}
}

func (d *ringDevice) write(s []float32) error {
	for len(s) > 0 {
		if d.closed.Load() {
			return errRingClosed
		}
		d.mu.Lock()
		k := min(len(d.buf)-d.n, len(s))
		w := (d.r + d.n) % len(d.buf)
		c := copy(d.buf[w:], s[:k])
		copy(d.buf, s[c:k])
		d.n += k
		d.mu.Unlock()
		s = s[k:]
		if len(s) == 0 {
			return nil
		}
		select {
		case <-d.space:
		case <-time.After(time.Second):
			// The unit stopped pulling.
			return errRingClosed
		}
	}
	return nil
}

// pull fills out with the frames written, and silence past them.
func (d *ringDevice) pull(out []float32) {
	d.mu.Lock()
	k := min(d.n, len(out))
	c := copy(out[:k], d.buf[d.r:])
	copy(out[c:k], d.buf)
	d.r = (d.r + k) % len(d.buf)
	d.n -= k
	d.mu.Unlock()
	clear(out[k:])
	select {
	case d.space <- struct{}{}:
	default:
	}
}

func (d *ringDevice) close() {
	d.closed.Store(true)
	select {
	case d.space <- struct{}{}:
	default:
	}
}
