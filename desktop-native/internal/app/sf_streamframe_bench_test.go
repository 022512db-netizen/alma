package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// BenchmarkStreamFrame is one frame of a reply streaming on screen: a
// delta of three words into a 40-turn chat, then the frame it asks for
// (build, layout, paint of the whole window, headless).
func BenchmarkStreamFrame(b *testing.B) {
	a := New()
	a.BenchLoad(40)
	tt := ui.NewTester(func(c *ui.Context) { a.View(c) }, 1440, 900)
	tt.Frame()
	words := BenchWords()
	seq := 0
	step := func() {
		seq++
		w := 3 * seq
		a.BenchStream(seq, words[w%len(words)]+words[(w+1)%len(words)]+words[(w+2)%len(words)])
		tt.Frame()
	}
	for range 50 {
		step()
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		step()
	}
}

// BenchmarkStreamDeltaOnly is the delta alone, without a frame.
func BenchmarkStreamDeltaOnly(b *testing.B) {
	a := New()
	a.BenchLoad(40)
	words := BenchWords()
	seq := 0
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		seq++
		w := 3 * seq
		a.BenchStream(seq, words[w%len(words)]+words[(w+1)%len(words)]+words[(w+2)%len(words)])
	}
}
