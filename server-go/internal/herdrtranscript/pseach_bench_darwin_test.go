package herdrtranscript

import (
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
)

func childCPU() time.Duration {
	var ru syscall.Rusage
	_ = syscall.Getrusage(syscall.RUSAGE_CHILDREN, &ru)
	return time.Duration(ru.Utime.Nano() + ru.Stime.Nano())
}

// BenchmarkLiveScans runs the Codex, agy and Claude process scans against
// this Mac's processes, with ps over the whole pid list (as before) and
// with psEachPid, and reports the CPU their children (pgrep, lsof, ps)
// used and how many they were, per scan. It only reads;
// ALMA_LIVE_PS_BENCH=1 runs it.
func BenchmarkLiveScans(b *testing.B) {
	if os.Getenv("ALMA_LIVE_PS_BENCH") == "" {
		b.Skip("ALMA_LIVE_PS_BENCH=1 runs it")
	}
	whole := func(name string, args ...string) string {
		out, _ := exec.Command(name, args...).Output()
		return string(out)
	}
	scans := map[string]func(run func(string, ...string) string){
		"codex": func(run func(string, ...string) string) { ScanCodexProcesses(CodexScan{Run: run}) },
		"agy":   func(run func(string, ...string) string) { AgyConversations(AgyScan{Run: run}, nil) },
		// ClaudeProcessConfigDirs' two commands.
		"claude": func(run func(string, ...string) string) {
			var pids []string
			for _, p := range strings.Fields(run("pgrep", "-f", "claude")) {
				pids = append(pids, p)
			}
			if len(pids) > 0 {
				run("ps", "-ww", "-E", "-o", "command=", "-p", strings.Join(pids, ","))
			}
		},
	}
	for _, name := range []string{"codex", "agy", "claude"} {
		for _, mode := range []string{"wholeList", "perPid"} {
			b.Run(name+"/"+mode, func(b *testing.B) {
				spawned := 0
				run := func(n string, a ...string) string { spawned++; return whole(n, a...) }
				if mode == "perPid" {
					run = func(n string, a ...string) string {
						if n == "ps" {
							if text, ok := psEachPid(a, func(x []string) string { spawned++; return whole(n, x...) }); ok {
								return text
							}
						}
						spawned++
						return whole(n, a...)
					}
				}
				scans[name](run) // the cache holds what's running, as in a server
				spawned = 0
				start := childCPU()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					scans[name](run)
				}
				b.StopTimer()
				b.ReportMetric(float64((childCPU()-start).Microseconds())/1000/float64(b.N), "childCPU-ms/op")
				b.ReportMetric(float64(spawned)/float64(b.N), "spawns/op")
			})
		}
	}
}
