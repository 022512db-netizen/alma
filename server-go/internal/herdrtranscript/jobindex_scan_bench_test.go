//go:build !windows

package herdrtranscript

import (
	"fmt"
	"syscall"
	"testing"
	"time"
)

// BenchmarkJobIndexRead is the job index's first read of a long Claude
// session (what each large transcript costs once per server start), 64 MB
// of it, fed a chunk at a time as the background read feeds it.
func BenchmarkJobIndexRead(b *testing.B) {
	for _, snake := range []bool{false, true} {
		b.Run(fmt.Sprint("snake=", snake), func(b *testing.B) {
			text := claudeLike(1, 64<<20, snake)
			b.SetBytes(int64(len(text)))
			b.ReportAllocs()
			cpu := func() time.Duration {
				var ru syscall.Rusage
				syscall.Getrusage(syscall.RUSAGE_SELF, &ru)
				return time.Duration(ru.Utime.Nano() + ru.Stime.Nano())
			}
			b.ResetTimer()
			c0 := cpu()
			for range b.N {
				jobIndexOf(text, lineChunk, indexJobLine)
			}
			d := cpu() - c0
			b.ReportMetric(float64(d)/float64(b.N), "cpu-ns/op")
			b.ReportMetric(float64(d)/float64(b.N)/(float64(len(text))/(1<<30))/1e6, "cpu-ms/GB")
		})
	}
}
