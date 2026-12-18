package herdr

import (
	"image"
	"image/color"
	"math/rand"
	"sync"
	"testing"
	"time"
)

// TestZ4H264RoundTrip encodes flat pictures with the OS's encoder and
// decodes them with the OS's decoder (the receiving side of rtc_peer.go):
// the first is an IDR with its parameter sets, a forced key frame later is
// one too, and the colours come back.
func TestZ4H264RoundTrip(t *testing.T) {
	profs := Z4H264Profiles()
	if len(profs) == 0 {
		t.Skip("no H.264 encoder on this machine")
	}
	t.Logf("profiles: %v", profs)
	for _, prof := range profs {
		t.Run(prof, func(t *testing.T) {
			const w, h = 320, 240
			var mu sync.Mutex
			var aus [][]byte
			var keys []bool
			enc, err := Z4NewH264(w, h, prof, 1_000_000, func(au []byte, key bool) {
				if au == nil {
					return
				}
				mu.Lock()
				aus = append(aus, au)
				keys = append(keys, key)
				mu.Unlock()
			})
			if err != nil {
				t.Fatal(err)
			}
			defer enc.Close()
			colors := []color.RGBA{{220, 30, 30, 255}, {30, 30, 220, 255}}
			n := 0
			for i := 0; i < 12; i++ {
				img := image.NewRGBA(image.Rect(0, 0, w, h))
				c := colors[(i/6)%2]
				for p := 0; p < len(img.Pix); p += 4 {
					img.Pix[p], img.Pix[p+1], img.Pix[p+2], img.Pix[p+3] = c.R, c.G, c.B, 255
				}
				if i == 3 {
					// The estimate falls: a bitrate change mid-stream (which
					// libopenh264 takes by reopening).
					enc.SetBitrate(300_000)
				}
				if err := enc.Encode(img, time.Duration(i)*33*time.Millisecond, i == 0 || i == 6); err != nil {
					t.Fatal(err)
				}
				n++
			}
			deadline := time.Now().Add(3 * time.Second)
			for {
				mu.Lock()
				got := len(aus)
				mu.Unlock()
				if got >= n || time.Now().After(deadline) {
					break
				}
				time.Sleep(20 * time.Millisecond)
			}
			mu.Lock()
			defer mu.Unlock()
			if len(aus) == 0 {
				t.Fatal("no access units")
			}
			if !keys[0] || !z4HasSPS(aus[0]) || !z4IsIDR(aus[0]) {
				t.Fatalf("first access unit: key=%v sps=%v idr=%v", keys[0], z4HasSPS(aus[0]), z4IsIDR(aus[0]))
			}
			nkeys := 0
			for i, k := range keys {
				if k {
					nkeys++
					if !z4HasSPS(aus[i]) {
						t.Fatalf("key frame %d without SPS", i)
					}
				}
			}
			if nkeys < 2 {
				t.Fatalf("forced key frame missing: %d keys in %d access units", nkeys, len(aus))
			}
			if rtcNewDecoder == nil {
				return
			}
			dec, err := rtcNewDecoder()
			if err != nil {
				t.Logf("no decoder: %v", err)
				return
			}
			defer dec.Close()
			frames := newRTCFrames()
			var seen []color.RGBA
			for _, au := range aus {
				before := frames.count()
				if err := dec.Decode(au, frames); err != nil {
					t.Fatalf("decode: %v", err)
				}
				if frames.count() != before {
					img, _ := frames.take()
					seen = append(seen, img.RGBAAt(w/2, h/2))
				}
			}
			if len(seen) == 0 {
				t.Fatal("nothing decoded")
			}
			near := func(a, b color.RGBA) bool {
				d := func(x, y uint8) int { return max(int(x)-int(y), int(y)-int(x)) }
				return d(a.R, b.R) < 24 && d(a.G, b.G) < 24 && d(a.B, b.B) < 24
			}
			if !near(seen[0], colors[0]) || !near(seen[len(seen)-1], colors[1]) {
				t.Fatalf("colours: first %v last %v (%d frames)", seen[0], seen[len(seen)-1], len(seen))
			}
		})
	}
}

func TestZ4ToYUVBandsMatchOneCore(t *testing.T) {
	// The picture split over cores converts to the same bytes as one pass.
	for _, sz := range [][2]int{{1920, 1080}, {3840, 2160}, {640, 360}, {1282, 722}, {64, 64}} {
		w, h := sz[0], sz[1]
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		rand.New(rand.NewSource(int64(w))).Read(img.Pix)
		cw := w / 2
		y1, uv1 := make([]byte, w*h), make([]byte, cw*2*(h/2))
		z4ToYUV(img, w, h, y1, w, uv1, uv1[1:], cw*2, 2)
		y2, uv2 := make([]byte, w*h), make([]byte, cw*2*(h/2))
		z4ToYUVRows(img, w, 0, h, y2, w, uv2, uv2[1:], cw*2, 2)
		if string(y1) != string(y2) || string(uv1) != string(uv2) {
			t.Fatalf("%dx%d: bands differ from one pass", w, h)
		}
	}
}

func BenchmarkZ4ToYUV1080p(b *testing.B) {
	img := image.NewRGBA(image.Rect(0, 0, 1920, 1080))
	y, uv := make([]byte, 1920*1080), make([]byte, 1920*540)
	for i := 0; i < b.N; i++ {
		z4ToYUV(img, 1920, 1080, y, 1920, uv, uv[1:], 1920, 2)
	}
}
