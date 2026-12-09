package app

import (
	"bytes"
	"encoding/base64"
	"io"
	"sync"
	"time"

	"github.com/egoist/mygo/audio"
)

// lib/ttsPlayer.ts playPipeline: synthesize three sentences ahead, decode
// each and schedule it at max(nextStart, now) on one gain node, so the
// sentences play back to back without a gap; a sentence that fails to
// synthesize or decode is skipped; the status turns "playing" when the
// first one is scheduled and back to idle when the last one ends. Here
// the sentences feed one streaming player through z2TtsDec, which blocks
// while the next sentence is still synthesizing (the mixer plays silence
// meanwhile, as the AudioContext does when nextStart is behind).

const (
	z2TtsLookahead = 3                      // LOOKAHEAD
	z2TtsStopRamp  = 30 * time.Millisecond  // STOP_RAMP_SECONDS
	z2TtsTeardown  = 100 * time.Millisecond // TEARDOWN_DELAY_MS
)

// z2TtsDec is the scheduled queue: interleaved samples at the first
// sentence's rate and channel count; later sentences are converted to it,
// as decodeAudioData resamples to the context's rate.
type z2TtsDec struct {
	rate, ch int
	mu       sync.Mutex
	cond     sync.Cond
	q        []float32
	fin      bool // every sentence is queued
	closed   bool
}

func z2NewTtsDec(rate, ch int) *z2TtsDec {
	d := &z2TtsDec{rate: rate, ch: ch}
	d.cond.L = &d.mu
	return d
}

func (d *z2TtsDec) SampleRate() int               { return d.rate }
func (d *z2TtsDec) Channels() int                 { return d.ch }
func (d *z2TtsDec) SetPosition(frame int64) error { return nil }
func (d *z2TtsDec) Len() int64                    { return -1 }

func (d *z2TtsDec) Read(buf []float32) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for len(d.q) == 0 && !d.fin && !d.closed {
		d.cond.Wait()
	}
	if d.closed || len(d.q) == 0 {
		return 0, io.EOF
	}
	n := min(len(buf), len(d.q))
	n -= n % d.ch
	copy(buf, d.q[:n])
	d.q = d.q[n:]
	return n, nil
}

// push queues one decoded sentence.
func (d *z2TtsDec) push(pcm []float32, rate, ch int) {
	pcm = z2TtsConvert(pcm, rate, ch, d.rate, d.ch)
	d.mu.Lock()
	d.q = append(d.q, pcm...)
	d.mu.Unlock()
	d.cond.Broadcast()
}

func (d *z2TtsDec) finish() {
	d.mu.Lock()
	d.fin = true
	d.mu.Unlock()
	d.cond.Broadcast()
}

func (d *z2TtsDec) Close() error {
	d.mu.Lock()
	d.closed = true
	d.mu.Unlock()
	d.cond.Broadcast()
	return nil
}

// z2TtsConvert maps interleaved samples from (rate, ch) to (toRate, toCh):
// channels by averaging or duplicating, the rate by linear interpolation.
func z2TtsConvert(pcm []float32, rate, ch, toRate, toCh int) []float32 {
	if ch != toCh {
		frames := len(pcm) / ch
		out := make([]float32, frames*toCh)
		for f := 0; f < frames; f++ {
			var sum float32
			for c := 0; c < ch; c++ {
				sum += pcm[f*ch+c]
			}
			if toCh == 1 {
				out[f] = sum / float32(ch)
				continue
			}
			for c := 0; c < toCh; c++ {
				out[f*toCh+c] = pcm[f*ch+min(c, ch-1)]
			}
		}
		pcm = out
	}
	if rate == toRate || rate <= 0 {
		return pcm
	}
	frames := len(pcm) / toCh
	n := int(int64(frames) * int64(toRate) / int64(rate))
	out := make([]float32, n*toCh)
	step := float64(rate) / float64(toRate)
	for i := 0; i < n; i++ {
		pos := float64(i) * step
		j := int(pos)
		t := float32(pos - float64(j))
		for c := 0; c < toCh; c++ {
			a := pcm[min(j, frames-1)*toCh+c]
			b := pcm[min(j+1, frames-1)*toCh+c]
			out[i*toCh+c] = a + (b-a)*t
		}
	}
	return out
}

// z2TtsDecode decodes one synthesized sentence (base64 audio).
func z2TtsDecode(b64 string) (pcm []float32, rate, ch int, ok bool) {
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return nil, 0, 0, false
	}
	d, _, err := audio.NewDecoder(bytes.NewReader(raw))
	if err != nil {
		return nil, 0, 0, false
	}
	rate, ch = d.SampleRate(), max(d.Channels(), 1)
	buf := make([]float32, 4096*ch)
	for {
		n, err := d.Read(buf)
		pcm = append(pcm, buf[:n]...)
		if err != nil || n == 0 {
			break
		}
	}
	if ch > 2 {
		pcm = z2TtsKeep(pcm, ch, 2)
		ch = 2
	}
	return pcm, rate, ch, len(pcm) > 0
}

func z2TtsKeep(pcm []float32, ch, keep int) []float32 {
	out := make([]float32, 0, len(pcm)/ch*keep)
	for i := 0; i+ch <= len(pcm); i += ch {
		out = append(out, pcm[i:i+keep]...)
	}
	return out
}

// z2TtsFadeOut is reset(): the gain ramps to 0 over 30ms and the player
// is torn down 100ms later.
func z2TtsFadeOut(pl *audio.Player, dec *z2TtsDec) {
	if pl == nil {
		if dec != nil {
			dec.Close()
		}
		return
	}
	go func() {
		const steps = 6
		v := pl.Volume()
		for k := 1; k <= steps; k++ {
			pl.SetVolume(v * float64(steps-k) / steps)
			time.Sleep(z2TtsStopRamp / steps)
		}
		time.Sleep(z2TtsTeardown - z2TtsStopRamp)
		pl.Close()
		if dec != nil {
			dec.Close()
		}
	}()
}

// ttsToggleSpeak is lib/ttsPlayer.ts toggleSpeak: a second click on the
// active id stops; otherwise stop whatever plays, split the text and run
// the pipeline.
func (a *App) ttsToggleSpeak(st *ttsState, id, text string) {
	st.mu.Lock()
	if st.playID == id && st.playStat != "" {
		st.mu.Unlock()
		a.ttsStop(st)
		return
	}
	st.mu.Unlock()
	a.ttsStop(st)
	a.vcStop() // vc_voice.go: read-aloud stops a voice capsule
	st.mu.Lock()
	gen := st.playGen
	st.playID, st.playStat = id, "loading"
	st.mu.Unlock()
	alive := func() bool {
		st.mu.Lock()
		defer st.mu.Unlock()
		return st.playGen == gen
	}
	idle := func() {
		st.mu.Lock()
		if st.playGen == gen {
			st.playGen++
			st.playID, st.playStat, st.player, st.z2dec = "", "", nil, nil
		}
		st.mu.Unlock()
		a.update(func() {})
	}
	// A cloud voice set to derive its speaking style hears the whole text
	// with each sentence (settings_speechprov.go, ttsAutoInstructions).
	styleContext := ""
	if a.ttsAutoStyle() {
		styleContext = text
	}
	go func() {
		sentences, err := a.client.TTSSplit(a.ctx, text)
		if !alive() {
			return
		}
		if err != nil || len(sentences) == 0 {
			idle()
			return
		}
		type result struct {
			pcm      []float32
			rate, ch int
			ok       bool
		}
		pending := make([]chan result, len(sentences))
		kick := func(i int) {
			if i >= len(sentences) || pending[i] != nil {
				return
			}
			ch := make(chan result, 1)
			pending[i] = ch
			go func(s string) {
				var r result
				if b64, err := a.client.TTSSynthesize(a.ctx, s, styleContext); err == nil {
					r.pcm, r.rate, r.ch, r.ok = z2TtsDecode(b64)
				}
				ch <- r
			}(sentences[i])
		}
		for i := range z2TtsLookahead {
			kick(i)
		}
		var dec *z2TtsDec
		for i := range sentences {
			r := <-pending[i]
			if !alive() {
				return
			}
			kick(i + z2TtsLookahead)
			if !r.ok {
				continue // skip a chunk that failed to synthesize
			}
			if dec != nil {
				dec.push(r.pcm, r.rate, r.ch)
				continue
			}
			dec = z2NewTtsDec(r.rate, r.ch)
			dec.push(r.pcm, r.rate, r.ch)
			pl := audio.NewPlayer(dec)
			pl.OnEnd(func() {
				pl.Close()
				idle()
			})
			st.mu.Lock()
			if st.playGen != gen {
				st.mu.Unlock()
				pl.Close()
				dec.Close()
				return
			}
			st.player, st.z2dec, st.playStat = pl, dec, "playing"
			st.mu.Unlock()
			a.update(func() {})
			pl.Play()
		}
		if !alive() {
			return
		}
		if dec == nil {
			idle()
			return
		}
		dec.finish()
	}()
}
