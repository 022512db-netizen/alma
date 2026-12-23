//go:build unix

package embedrun

import (
	"fmt"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"
)

func cpuTime() time.Duration {
	var u syscall.Rusage
	_ = syscall.Getrusage(syscall.RUSAGE_SELF, &u)
	return time.Duration(u.Utime.Nano() + u.Stime.Nano())
}

// ALMA_EMBEDRUN_E5_DIR=<model folder> go test -run '^$' -bench Embed ./internal/embedrun
//
// What one text costs, by its length in tokens: CPU time over all threads,
// which a busy machine disturbs less than the wall clock.
func BenchmarkEmbed(b *testing.B) {
	dir := os.Getenv("ALMA_EMBEDRUN_E5_DIR")
	if dir == "" {
		b.Skip("ALMA_EMBEDRUN_E5_DIR not set")
	}
	m, err := Load(dir)
	if err != nil {
		b.Fatal(err)
	}
	long := strings.Repeat("今天的会议讨论了发布计划, and the build server was slow again. ", 60)
	for _, n := range []int{16, 64, 256, 512} {
		text := long[:0]
		for i := range long { // the longest prefix of n tokens
			if i > 0 && len(m.Tokens(long[:i])) > n {
				break
			}
			text = long[:i]
			if n == 512 && i > 3000 {
				text = long
				break
			}
		}
		b.Run(fmt.Sprintf("tokens=%d", len(m.Tokens(text))), func(b *testing.B) {
			b.ReportAllocs()
			c := cpuTime()
			for b.Loop() {
				if _, err := m.Embed(text); err != nil {
					b.Fatal(err)
				}
			}
			b.ReportMetric(float64(cpuTime()-c)/float64(b.N)/1e6, "cpu-ms/op")
		})
	}
}
