package threads

// Request build R7b4 (PLAN.md "R7b"): the Node→Go HTTP calls a Go turn's
// prepare still made — the workspace snapshot (turn/snapshot), the title
// hand-over (title/schedule) and the rearview marks (rearview-node) — go as
// go_call frames on the bridge socket instead. Node sends, where it posted,
//
//	{"type":"__alma_go","op":"go_call","reqId":"…","path":"/__alma_go/…",
//	 "body":"<the JSON body it would have posted, as a string>"}
//
// and Go runs the same handler the route runs and answers
//
//	{"type":"__alma_go","op":"go_call_done","reqId":"…","status":200,
//	 "body":"<the response body>"}
//
// Node awaits each answer where it awaited the HTTP response, so the calls
// keep their order (the rearview queue, the title chain). A path Go does not
// serve here answers status 404 and Node posts it over HTTP as before.

import (
	"bytes"
	"context"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// GoCallEnv tells the Node child Go answers go_call frames (R7b4).
const GoCallEnv = "ALMA_GO_PREPARE_FRAMES"

// goCallTimeout bounds one go_call's handler (Node waits 120 s).
const goCallTimeout = 110 * time.Second

// GoCallEnabled: R7b4's kill switch is ALMA_NODE_GEN_PREPARE=1 (and
// ALMA_NODE_GEN_OWNER / ALMA_NODE_GEN_REGISTRY, which keep the whole
// generation Node's).
func GoCallEnabled() bool {
	return os.Getenv("ALMA_NODE_GEN_PREPARE") != "1" && os.Getenv("ALMA_NODE_GEN_OWNER") != "1" &&
		os.Getenv("ALMA_NODE_GEN_REGISTRY") != "1"
}

// GoCallChildEnv sets GoCallEnv=1 when Go streams turns and R7b4 is on.
func GoCallChildEnv(env []string, goTurns bool) []string {
	out := env[:0:0]
	for _, kv := range env {
		if !strings.HasPrefix(kv, GoCallEnv+"=") {
			out = append(out, kv)
		}
	}
	if goTurns && GoCallEnabled() {
		out = append(out, GoCallEnv+"=1")
	}
	return out
}

// GoCallFunc returns the handler that serves path for a go_call, or nil
// when Go does not serve it (Node then posts it over HTTP).
type GoCallFunc func(path string) http.HandlerFunc

// onGoCall answers one go_call off the upstream read goroutine.
func (s *Service) onGoCall(msg []byte) {
	v, err := jsonx.Parse(msg)
	in, ok := jsonx.AsObject(v)
	reqID, _ := in.Val("reqId").(string)
	path, _ := in.Val("path").(string)
	body, _ := in.Val("body").(string)
	if err != nil || !ok || reqID == "" || path == "" {
		log.Printf("[go-call] bad go_call frame: %v", err)
		return
	}
	go func() {
		frame := jsonx.NewObject()
		frame.Set("type", "__alma_go")
		frame.Set("op", "go_call_done")
		frame.Set("reqId", reqID)
		var h http.HandlerFunc
		if s.Calls != nil {
			h = s.Calls(path)
		}
		if h == nil {
			frame.Set("status", http.StatusNotFound)
			frame.Set("body", "")
		} else {
			ctx, cancel := context.WithTimeout(context.Background(), goCallTimeout)
			req, _ := http.NewRequestWithContext(ctx, http.MethodPost, path, bytes.NewReader([]byte(body)))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			h(rec, req)
			cancel() // as a route's request context ends with its handler
			frame.Set("status", rec.Code)
			frame.Set("body", rec.Body.String())
		}
		ctx, cancel := context.WithTimeout(context.Background(), goCallTimeout)
		defer cancel()
		if err := s.Channel.SendUpstream(ctx, jsonx.Marshal(frame)); err != nil {
			log.Printf("[go-call] go_call_done %s: %v", reqID, err)
		}
	}()
}
