package raftbridge

import (
	"bytes"
	"context"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// ActivityPath is RAFT_ACTIVITY_PATH (raft-status.ts).
const ActivityPath = "/internal/agent-api/activity"

// report is RaftStatusReport.
type report struct {
	status, detail, hook, tool string
}

// statusEvent is raftStatusEvent.
func statusEvent(r report, now time.Time, id string) *jsonx.Object {
	detail := jsonx.TrimJS(reSpaces.ReplaceAllString(r.detail, " "))
	o := jsonx.NewObject()
	o.Set("schema", "raft-activity.v1")
	o.Set("eventId", "alma_"+id)
	o.Set("status", r.status)
	o.Set("occurredAt", now.UTC().Format("2006-01-02T15:04:05.000Z"))
	if r.hook != "" {
		o.Set("hookEventName", r.hook)
	}
	if r.tool != "" {
		o.Set("toolName", cut16(r.tool, 120))
	}
	if detail != "" {
		if len(utf16.Encode([]rune(detail))) > 200 {
			detail = cut16(detail, 199) + "…"
		}
		o.Set("detail", detail)
	}
	return o
}

// cut16 is s.slice(0, n) in UTF-16 units (a split pair keeps U+FFFD).
func cut16(s string, n int) string {
	u := utf16.Encode([]rune(s))
	if len(u) <= n {
		return s
	}
	return string(utf16.Decode(u[:n]))
}

// reporter is RaftStatusReporter: reports go out in order, one request at a
// time; a status equal to the last one is dropped unless it carries a hook
// event.
type reporter struct {
	base, cred string
	http       *http.Client
	logf       func(string, ...any)
	now        func() time.Time
	newID      func() string

	mu       sync.Mutex
	queue    []*jsonx.Object
	last     string
	flushing chan struct{} // closed when the flush ends
	failures int
}

func (r *reporter) report(rep report) {
	r.mu.Lock()
	defer r.mu.Unlock()
	key := rep.status + "|" + rep.detail
	if key == r.last && rep.hook == "" {
		return
	}
	r.last = key
	r.queue = append(r.queue, statusEvent(rep, r.now(), r.newID()))
	if len(r.queue) > 50 {
		r.queue = r.queue[len(r.queue)-50:]
	}
	if r.flushing == nil {
		done := make(chan struct{})
		r.flushing = done
		go r.flush(done)
	}
}

// idle waits for what was reported so far, at most d.
func (r *reporter) idle(d time.Duration) {
	deadline := time.After(d)
	for {
		r.mu.Lock()
		ch := r.flushing
		r.mu.Unlock()
		if ch == nil {
			return
		}
		select {
		case <-ch:
		case <-deadline:
			return
		}
	}
}

func (r *reporter) flush(done chan struct{}) {
	for {
		r.mu.Lock()
		events := r.queue
		r.queue = nil
		if len(events) == 0 {
			r.flushing = nil
			r.mu.Unlock()
			close(done)
			return
		}
		r.mu.Unlock()
		arr := make([]any, len(events))
		for i, e := range events {
			arr[i] = e
		}
		body := jsonx.NewObject()
		body.Set("schema", "raft-agent-activity-ingest.v1")
		body.Set("adapterInstance", "alma")
		body.Set("events", arr)
		status, err := r.post(jsonx.Marshal(body))
		r.mu.Lock()
		switch {
		case err != nil:
			if r.failures < 3 {
				r.logf("status report failed: %v", err)
			}
			r.failures++
		case status < 200 || status > 299:
			if r.failures < 3 {
				r.logf("status report failed: HTTP %d", status)
			}
			r.failures++
		default:
			r.failures = 0
		}
		r.mu.Unlock()
	}
}

func (r *reporter) post(body []byte) (int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(r.base, "/")+ActivityPath, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("authorization", "Bearer "+r.cred)
	req.Header.Set("content-type", "application/json")
	req.Header.Set("accept", "application/json")
	req.Header.Set("x-raft-client", "sdk")
	resp, err := r.http.Do(req)
	if err != nil {
		return 0, err
	}
	resp.Body.Close()
	return resp.StatusCode, nil
}
