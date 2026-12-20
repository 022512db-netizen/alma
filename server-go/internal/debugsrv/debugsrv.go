// Package debugsrv is an opt-in diagnostics listener: net/http/pprof and a
// /debug/mem JSON of the runtime's memory metrics, on a loopback address
// given in ALMA_DEBUG_ADDR (e.g. 127.0.0.1:6061). Unset, nothing listens.
// It never binds a non-loopback address.
package debugsrv

import (
	"encoding/json"
	"log"
	"net"
	"net/http"
	"net/http/pprof"
	"os"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	rpprof "runtime/pprof"
	"strings"
	"time"
)

// Env names the address variable.
const Env = "ALMA_DEBUG_ADDR"

// Start listens on ALMA_DEBUG_ADDR when it is a loopback address.
func Start() {
	addr := strings.TrimSpace(os.Getenv(Env))
	if addr == "" {
		return
	}
	if !Loopback(addr) {
		log.Printf("[debug] %s=%q is not a loopback address; not listening", Env, addr)
		return
	}
	l, err := net.Listen("tcp", addr)
	if err != nil {
		log.Printf("[debug] listen %s: %v", addr, err)
		return
	}
	log.Printf("[debug] pprof and /debug/mem on http://%s", l.Addr())
	go func() { _ = http.Serve(l, Handler()) }()
}

// Loopback says whether addr (host:port) names a loopback host.
func Loopback(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// Handler serves /debug/pprof/* and /debug/mem.
func Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/debug/pprof/", pprof.Index)
	mux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
	mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("/debug/pprof/trace", pprof.Trace)
	mux.HandleFunc("/debug/mem", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("gc") == "1" {
			runtime.GC()
			debug.FreeOSMemory()
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(Mem())
	})
	return mux
}

var memMetrics = []string{
	"/gc/heap/live:bytes",
	"/gc/heap/goal:bytes",
	"/gc/gogc:percent",
	"/gc/gomemlimit:bytes",
	"/gc/cycles/total:gc-cycles",
	"/memory/classes/total:bytes",
	"/memory/classes/heap/objects:bytes",
	"/memory/classes/heap/unused:bytes",
	"/memory/classes/heap/free:bytes",
	"/memory/classes/heap/released:bytes",
	"/memory/classes/heap/stacks:bytes",
	"/memory/classes/os-stacks:bytes",
	"/memory/classes/metadata/other:bytes",
	"/memory/classes/other:bytes",
	"/sched/goroutines:goroutines",
	"/sched/gomaxprocs:threads",
}

// Mem is a snapshot of the runtime's memory metrics, by metric name, plus
// threads (OS threads created) and at (Unix ms).
func Mem() map[string]any {
	s := make([]metrics.Sample, len(memMetrics))
	for i, n := range memMetrics {
		s[i].Name = n
	}
	metrics.Read(s)
	out := make(map[string]any, len(s)+2)
	for _, m := range s {
		switch m.Value.Kind() {
		case metrics.KindUint64:
			out[m.Name] = m.Value.Uint64()
		case metrics.KindFloat64:
			out[m.Name] = m.Value.Float64()
		}
	}
	out["threads"] = rpprof.Lookup("threadcreate").Count()
	out["at"] = time.Now().UnixMilli()
	return out
}
