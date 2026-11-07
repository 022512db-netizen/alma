package app

import (
	"io"
	"testing"
	"time"
)

// The pipeline's queue plays sentences back to back: Read blocks while the
// next one synthesizes, ends only after finish, and a stop unblocks it.
func TestZ2TtsDecQueue(t *testing.T) {
	d := z2NewTtsDec(24000, 1)
	d.push([]float32{1, 2, 3}, 24000, 1)
	buf := make([]float32, 8)
	if n, err := d.Read(buf); n != 3 || err != nil {
		t.Fatalf("first read = %d %v", n, err)
	}
	got := make(chan int, 1)
	go func() {
		n, _ := d.Read(buf)
		got <- n
	}()
	select {
	case n := <-got:
		t.Fatalf("read returned %d before the next sentence", n)
	case <-time.After(50 * time.Millisecond):
	}
	d.push([]float32{4, 5}, 24000, 1)
	if n := <-got; n != 2 || buf[0] != 4 || buf[1] != 5 {
		t.Fatalf("second read = %d %v", n, buf[:2])
	}
	d.finish()
	if n, err := d.Read(buf); n != 0 || err != io.EOF {
		t.Fatalf("after finish = %d %v", n, err)
	}

	d = z2NewTtsDec(24000, 1)
	go func() {
		time.Sleep(20 * time.Millisecond)
		d.Close()
	}()
	if n, err := d.Read(buf); n != 0 || err != io.EOF {
		t.Fatalf("after close = %d %v", n, err)
	}
}

// A sentence at another rate or channel count is converted to the first's.
func TestZ2TtsConvert(t *testing.T) {
	out := z2TtsConvert([]float32{0, 1, 0, 1}, 24000, 1, 48000, 1)
	if len(out) != 8 || out[1] != 0.5 || out[2] != 1 {
		t.Fatalf("upsampled = %v", out)
	}
	out = z2TtsConvert([]float32{1, 0, 0.5, 0.5}, 24000, 2, 24000, 1)
	if len(out) != 2 || out[0] != 0.5 || out[1] != 0.5 {
		t.Fatalf("downmixed = %v", out)
	}
	out = z2TtsConvert([]float32{0.25}, 24000, 1, 24000, 2)
	if len(out) != 2 || out[0] != 0.25 || out[1] != 0.25 {
		t.Fatalf("upmixed = %v", out)
	}
}
