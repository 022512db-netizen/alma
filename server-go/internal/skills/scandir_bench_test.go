//go:build !windows

package skills

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// BenchmarkScanDir is one look at a skills folder of 150 skills the size
// of benchSkillMd, as each load after the list is 30 s old.
func BenchmarkScanDir(b *testing.B) {
	dir := b.TempDir()
	md := benchSkillMd()
	for i := range 150 {
		d := filepath.Join(dir, fmt.Sprintf("skill-%03d", i))
		if err := os.MkdirAll(d, 0o755); err != nil {
			b.Fatal(err)
		}
		f := filepath.Join(d, "SKILL.md")
		if err := os.WriteFile(f, []byte(strings.Replace(md, "release-flow", fmt.Sprintf("release-flow-%d", i), 1)), 0o644); err != nil {
			b.Fatal(err)
		}
		old := time.Now().Add(-time.Hour)
		if err := os.Chtimes(f, old, old); err != nil {
			b.Fatal(err)
		}
	}
	scanDir(dir, "personal")
	b.ReportAllocs()
	var r0, r1 syscall.Rusage
	_ = syscall.Getrusage(syscall.RUSAGE_SELF, &r0)
	for b.Loop() {
		if n := len(scanDir(dir, "personal")); n != 150 {
			b.Fatal(n)
		}
	}
	_ = syscall.Getrusage(syscall.RUSAGE_SELF, &r1)
	cpu := r1.Utime.Nano() + r1.Stime.Nano() - r0.Utime.Nano() - r0.Stime.Nano()
	b.ReportMetric(float64(cpu)/float64(b.N), "cpu-ns/op")
}
