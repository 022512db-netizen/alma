package app

// Launch and memory tracing for performance work, off unless asked for:
//
//   - ALMA_LAUNCH_TRACE=1 logs, once each, when main started, the first
//     frame showed and the chat list first drew with chats in it: ms since
//     the process started, CPU ms used by then, and the Go heap.
//   - ALMA_HEAPPROF_DIR=<dir> writes a heap profile and the runtime's
//     memory classes there on SIGUSR2 (not on Windows).
//   - ALMA_LAUNCH_CPUPROF=<file> profiles the CPU from main to the first
//     frame.

import (
	"fmt"
	"log"
	"os"
	"runtime/metrics"
	"runtime/pprof"
	"strings"
	"sync"
	"time"
)

var (
	launchTraceOn   = os.Getenv("ALMA_LAUNCH_TRACE") != ""
	launchTraceMu   sync.Mutex
	launchTraceSeen = map[string]bool{}
	launchCPUProf   *os.File
)

// LaunchMark logs what happened at this point of the launch, once.
func LaunchMark(what string) {
	if !launchTraceOn {
		return
	}
	launchTraceMu.Lock()
	defer launchTraceMu.Unlock()
	if launchTraceSeen[what] {
		return
	}
	launchTraceSeen[what] = true
	since := time.Duration(-1)
	if t, ok := processStart(); ok {
		since = time.Since(t)
	}
	log.Printf("launch-trace: %s at=%.1fms cpu=%.1fms %s", what, float64(since)/1e6, float64(processCPU())/1e6, memClasses())
	switch p := os.Getenv("ALMA_LAUNCH_CPUPROF"); {
	case p == "":
	case what == "main":
		if f, err := os.Create(p); err == nil && pprof.StartCPUProfile(f) == nil {
			launchCPUProf = f
		}
	case what == "first-frame" && launchCPUProf != nil:
		pprof.StopCPUProfile()
		launchCPUProf.Close()
		launchCPUProf = nil
	}
}

// launchMarkChats marks the chat list's first build with chats in it.
func (a *App) launchMarkChats() {
	if launchTraceOn && a.threadsReady && len(a.threads) > 0 {
		LaunchMark("chat-list")
	}
}

// memClasses is the Go runtime's memory, in MB, by class.
func memClasses() string {
	names := []string{
		"/memory/classes/total:bytes",
		"/memory/classes/heap/objects:bytes",
		"/gc/heap/live:bytes",
		"/memory/classes/heap/free:bytes",
		"/memory/classes/heap/released:bytes",
		"/memory/classes/heap/stacks:bytes",
		"/memory/classes/os-stacks:bytes",
		"/memory/classes/metadata/other:bytes",
	}
	s := make([]metrics.Sample, len(names))
	for i, n := range names {
		s[i].Name = n
	}
	metrics.Read(s)
	var b strings.Builder
	for i, n := range names {
		if s[i].Value.Kind() != metrics.KindUint64 {
			continue
		}
		short := strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(n, "/memory/classes/"), "/gc/"), ":bytes")
		fmt.Fprintf(&b, "%s=%.1f ", short, float64(s[i].Value.Uint64())/(1<<20))
	}
	return strings.TrimSpace(b.String())
}
