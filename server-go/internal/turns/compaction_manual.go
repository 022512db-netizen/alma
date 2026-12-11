package turns

// go-bridge(compaction) C6: POST /api/threads/:id/compact's compactContext,
// in Go. Node keeps the route — the thread and its effective messages, the
// summary model choice, the window and the fixed overhead / wire ratio it
// remembers, the broadcasts, the wire-scale counts, persistCompactionResult
// and the JSON answer — and, when the summary model is a DB provider Go
// builds, POSTs the call here (ALMA_GO_COMPACT_URL + CompactManualPath):
//
//	{"threadId":"…","input":{…TurnStartInput…}}
//
// Go answers {"node":true} at once when it cannot reproduce the call (Node
// runs its own compactContext), else a 200 whose body is keepalive spaces
// and then {"result":UICompactResult}. ALMA_NODE_COMPACT_MANUAL=1 (or
// ALMA_NODE_COMPACT=1) keeps every call in Node: the URL is not handed to
// Node and the handler refuses.

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"strings"
	"time"
)

const (
	// CompactManualPath is the Node → Go call.
	CompactManualPath = "/__alma_go/compact/manual"
	// CompactManualEnv hands Node the Go server's base URL.
	CompactManualEnv = "ALMA_GO_COMPACT_URL"
)

// CompactManualEnabled is false under the kill switches.
func CompactManualEnabled() bool {
	return os.Getenv("ALMA_NODE_COMPACT_MANUAL") != "1" && os.Getenv("ALMA_NODE_COMPACT") != "1"
}

// CompactManualChildEnv sets CompactManualEnv when Go streams the turns and
// the kill switches are off.
func CompactManualChildEnv(env []string, goTurns bool, url string) []string {
	out := env[:0:0]
	for _, kv := range env {
		if !strings.HasPrefix(kv, CompactManualEnv+"=") {
			out = append(out, kv)
		}
	}
	if goTurns && CompactManualEnabled() {
		out = append(out, CompactManualEnv+"="+url)
	}
	return out
}

// compactManualKeepAlive is how often a running call writes a space.
var compactManualKeepAlive = 15 * time.Second

// ServeCompactManual is CompactManualPath.
func (r *Runner) ServeCompactManual(w http.ResponseWriter, req *http.Request) {
	var body struct {
		ThreadID string          `json:"threadId"`
		Input    json.RawMessage `json:"input"`
		// Purpose "token-limit" (G280): the token-limit recovery's
		// compactContext, with the turn's system prompt.
		Purpose string `json:"purpose"`
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	refuse := func() { _, _ = w.Write([]byte(`{"node":true}`)) }
	if !CompactManualEnabled() || json.NewDecoder(req.Body).Decode(&body) != nil || body.ThreadID == "" {
		refuse()
		return
	}
	tag := "[ManualCompact]"
	if body.Purpose == "token-limit" {
		tag = "[TokenLimit:Compact]"
	}
	ui, sum, ok := r.planCompactInput(body.ThreadID, body.Input, tag)
	if !ok {
		refuse()
		return
	}
	plan, err := planUICompaction(ui)
	if err != nil {
		refuse()
		return
	}
	log.Printf("%s thread %s: Go compacts (C6)", tag, body.ThreadID)
	w.WriteHeader(http.StatusOK)
	rc := http.NewResponseController(w)
	_ = rc.Flush()
	// Node's compactContext is not cancelled when the client goes away.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(req.Context()), 15*time.Minute)
	defer cancel()
	done := make(chan *UICompactResult, 1)
	go func() { done <- plan.run(ctx, sum) }()
	tick := time.NewTicker(compactManualKeepAlive)
	defer tick.Stop()
	for {
		select {
		case res := <-done:
			b, err := json.Marshal(map[string]any{"result": res})
			if err != nil {
				b = []byte(`{"error":"marshal"}`)
			}
			_, _ = w.Write(b)
			return
		case <-tick.C:
			_, _ = w.Write([]byte(" "))
			_ = rc.Flush()
		}
	}
}
