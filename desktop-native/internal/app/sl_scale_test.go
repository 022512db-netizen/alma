package app

import (
	"math/rand"
	"testing"
)

func TestSlScaleBGRAHalf(t *testing.T) {
	// 4×2 → 2×1: each output pixel the mean of a 2×2 block.
	src := []byte{
		0, 0, 0, 0, 4, 8, 12, 16, 100, 100, 100, 100, 200, 200, 200, 200,
		8, 8, 8, 8, 4, 0, 4, 0, 50, 50, 50, 50, 50, 50, 50, 50,
	}
	dst := make([]byte, 2*1*4)
	slScaleBGRA(dst, 2, 1, src, 4, 2)
	want := []byte{4, 4, 6, 6, 100, 100, 100, 100}
	if string(dst) != string(want) {
		t.Fatalf("got %v, want %v", dst, want)
	}
}

func TestSlScaleBGRAOddRatio(t *testing.T) {
	// 2560×1440 → 1920×1080 and 3840×2160 → 1280×720: a flat picture stays
	// flat (every area counted with its true size), every byte written.
	for _, c := range [][4]int{{2560, 1440, 1920, 1080}, {3840, 2160, 1280, 720}, {1366, 768, 1280, 720}} {
		sw, sh, dw, dh := c[0], c[1], c[2], c[3]
		src := make([]byte, sw*sh*4)
		for i := 0; i < len(src); i += 4 {
			src[i], src[i+1], src[i+2], src[i+3] = 10, 20, 30, 255
		}
		dst := make([]byte, dw*dh*4)
		slScaleBGRA(dst, dw, dh, src, sw, sh)
		for i := 0; i < len(dst); i += 4 {
			if dst[i] != 10 || dst[i+1] != 20 || dst[i+2] != 30 || dst[i+3] != 255 {
				t.Fatalf("%v: pixel %d = %v", c, i/4, dst[i:i+4])
			}
		}
	}
}

func TestSlScaleBGRABandsMatchOneCore(t *testing.T) {
	// The bands on several cores give exactly what one pass does.
	sw, sh, dw, dh := 1999, 1201, 1280, 769
	src := make([]byte, sw*sh*4)
	rand.New(rand.NewSource(1)).Read(src)
	got := make([]byte, dw*dh*4)
	slScaleBGRA(got, dw, dh, src, sw, sh)
	// Against a plain per-pixel reference.
	for y := 0; y < dh; y++ {
		row := make([]byte, dw*4)

		y0, y1 := y*sh/dh, (y+1)*sh/dh
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for x := 0; x < dw; x++ {
			x0, x1 := x*sw/dw, (x+1)*sw/dw
			if x1 <= x0 {
				x1 = x0 + 1
			}
			for ch := 0; ch < 4; ch++ {
				var s, n uint32
				for sy := y0; sy < y1; sy++ {
					for sx := x0; sx < x1; sx++ {
						s += uint32(src[(sy*sw+sx)*4+ch])
						n++
					}
				}
				row[4*x+ch] = byte((s + n/2) / n)
			}
		}
		if string(row) != string(got[y*dw*4:(y+1)*dw*4]) {
			t.Fatalf("row %d differs", y)
		}
	}
}

func BenchmarkSlScaleBGRA4K(b *testing.B) {
	src := make([]byte, 3840*2160*4)
	dst := make([]byte, 1920*1080*4)
	b.SetBytes(int64(len(src)))
	for i := 0; i < b.N; i++ {
		slScaleBGRA(dst, 1920, 1080, src, 3840, 2160)
	}
}
