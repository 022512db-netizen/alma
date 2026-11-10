package herdr

import (
	"encoding/base64"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// The chunk electron/chrome-live-audio.ts encodes (its test keeps the
// fixture in step) decodes to the sines it was made from.
func TestRemoteAudioDecodesThePageEncoder(t *testing.T) {
	raw, err := os.ReadFile("testdata/remote_audio.json")
	if err != nil {
		t.Fatal(err)
	}
	var fx struct{ Data string }
	if err := json.Unmarshal(raw, &fx); err != nil {
		t.Fatal(err)
	}
	b, _ := base64.StdEncoding.DecodeString(fx.Data)
	s, ok := decodeRemoteAudio(b)
	if !ok || len(s) != 2*2048 {
		t.Fatalf("decoded %d samples, ok %v", len(s), ok)
	}
	for ch, want := range []struct{ amp, hz float64 }{{0.4, 440}, {-0.25, 1000}} {
		var sig, noise float64
		// ADPCM starts from zero with the smallest step: past its first few ms.
		for k := 240; k < 2048; k++ {
			x := want.amp * math.Sin(2*math.Pi*want.hz*float64(k)/remoteAudioRate)
			d := float64(s[2*k+ch]) - x
			sig += x * x
			noise += d * d
		}
		if snr := 10 * math.Log10(sig/noise); snr < 20 {
			t.Fatalf("channel %d: SNR %.1f dB", ch, snr)
		}
	}
	if _, ok := decodeRemoteAudio([]byte{1, 2, 3}); ok {
		t.Fatal("a short chunk decoded")
	}
}

// Sound waits for the prebuffer, is handed over only a little ahead of
// what is heard, and a pile-up is trimmed to the newest.
func TestRemoteAudioQueue(t *testing.T) {
	a := newRemoteAudio()
	var heard int64
	a.heard = func() int64 { return heard }
	got := make(chan int, 1)
	go func() {
		n, _ := a.Read(make([]float32, 4096))
		got <- n
	}()
	a.push(make([]float32, 2*remoteAudioPrebuffer/2))
	select {
	case <-got:
		t.Fatal("played before the prebuffer was in")
	case <-time.After(50 * time.Millisecond):
	}
	a.push(make([]float32, 2*remoteAudioPrebuffer))
	if n := <-got; n != 4096 {
		t.Fatalf("read %d", n)
	}
	// Far ahead of what is heard: it waits.
	a.out = remoteAudioAhead
	go func() {
		n, _ := a.Read(make([]float32, 4096))
		got <- n
	}()
	select {
	case <-got:
		t.Fatal("handed over too far ahead")
	case <-time.After(50 * time.Millisecond):
	}
	a.mu.Lock()
	heard = remoteAudioAhead
	a.mu.Unlock()
	<-got
	a.push(make([]float32, 2*remoteAudioMax+2))
	a.mu.Lock()
	n := len(a.q)
	a.mu.Unlock()
	if n != 2*remoteAudioKeep {
		t.Fatalf("queued %d after a pile-up", n)
	}
	a.Close()
	if _, err := a.Read(make([]float32, 8)); err == nil {
		t.Fatal("read after close")
	}
}

// The Remote Browser plays the tab's sound, shows it has some, mutes, and
// stops it on close.
func TestBrowserLivePlaysSound(t *testing.T) {
	raw, _ := os.ReadFile("testdata/remote_audio.json")
	var fx struct{ Data string }
	_ = json.Unmarshal(raw, &fx)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		ctx := r.Context()
		for _, m := range []map[string]any{
			{"type": "status", "bound": true, "url": "https://a.b/"},
			{"type": "audio", "data": fx.Data, "rate": 24000, "channels": 2, "codec": "ima-adpcm"},
			{"type": "audio", "data": fx.Data, "rate": 24000, "channels": 2, "codec": "ima-adpcm"},
		} {
			b, _ := json.Marshal(m)
			_ = c.Write(ctx, websocket.MessageText, b)
		}
		for {
			if _, _, err := c.Read(ctx); err != nil {
				return
			}
		}
	}))
	defer srv.Close()

	played := make(chan *remoteAudio, 1)
	var volume []float64
	stopped := make(chan struct{})
	defer func(f func(*remoteAudio) (func(float64), func())) { remoteAudioOut = f }(remoteAudioOut)
	remoteAudioOut = func(d *remoteAudio) (func(float64), func()) {
		played <- d
		return func(v float64) { volume = append(volume, v) }, func() { close(stopped) }
	}

	l := NewBrowserLive(&Backend{Base: srv.URL, HTTP: srv.Client()}, 7, nil)
	var d *remoteAudio
	select {
	case d = <-played:
	case <-time.After(5 * time.Second):
		t.Fatal("no sound played")
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		d.mu.Lock()
		n := len(d.q)
		d.mu.Unlock()
		if n == 2*2*2048 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("queued %d samples", n)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if st := l.State(); !st.Sound || st.Muted {
		t.Fatalf("state %+v", st)
	}
	l.SetMuted(true)
	if len(volume) != 1 || volume[0] != 0 || !l.State().Muted {
		t.Fatalf("muted: volume %v", volume)
	}
	l.Close()
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("sound not stopped on close")
	}
}
