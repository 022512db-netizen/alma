//go:build !windows && !js

package app

import (
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"syscall"
	"time"
)

// processCPU is the user and system CPU time the process used.
func processCPU() time.Duration {
	var ru syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &ru) != nil {
		return 0
	}
	return time.Duration(ru.Utime.Nano() + ru.Stime.Nano())
}

func init() {
	dir := os.Getenv("ALMA_HEAPPROF_DIR")
	if dir == "" {
		return
	}
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGUSR2)
	go func() {
		for n := 0; ; n++ {
			<-ch
			runtime.GC()
			p := filepath.Join(dir, fmt.Sprintf("heap-%d-%d.pb.gz", os.Getpid(), n))
			if f, err := os.Create(p); err == nil {
				_ = pprof.WriteHeapProfile(f)
				f.Close()
			}
			log.Printf("heap-trace: %d %s", n, memClasses())
		}
	}()
}
