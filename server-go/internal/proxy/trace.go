package proxy

import (
	"log"
	"net/http"
	"os"
	"regexp"
	"strings"
)

// traceOn is ALMA_GO_BRIDGE_TRACE=1: each request Go hands to Node is
// logged (G18's tally of what still reaches the Node server unmatched).
var traceOn = os.Getenv("ALMA_GO_BRIDGE_TRACE") == "1"

var idSegment = regexp.MustCompile(`^[A-Za-z0-9_.:%-]*[0-9][A-Za-z0-9_.:%-]*$`)

// TracePath is the URL path with each segment holding a digit (ids, dates,
// ports) written ":id", so one route counts once.
func TracePath(p string) string {
	segs := strings.Split(p, "/")
	for i, s := range segs {
		if len(s) >= 6 && idSegment.MatchString(s) {
			segs[i] = ":id"
		}
	}
	return strings.Join(segs, "/")
}

// Trace logs "[GoProxy] <why> <METHOD> <path>" when tracing is on; why is
// unmatched (no Go route), defer (a Go route handed it back) or ws.
func Trace(why string, r *http.Request) {
	if !traceOn {
		return
	}
	log.Printf("[GoProxy] %s %s %s", why, r.Method, TracePath(r.URL.Path))
}
