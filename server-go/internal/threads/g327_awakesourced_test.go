package threads

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

const g327Cron = `{"type":"generate_response","data":{"threadId":"th5","model":"p1:m1","source":"cron","userMessageMetadata":{"sentAtTimeZone":"UTC","cronRunId":"r1","cronAttemptId":"a1"},"userMessage":{"role":"user","parts":[{"type":"text","text":"check the inbox"}]}}}`

// TestG327AwakeSourced: with Node up, a cron run's send over its own
// bridged socket is entered in Go and run as a Node-less turn, with the
// run's identity kept for its stop; Node's handler never sees it.
func TestG327AwakeSourced(t *testing.T) {
	calls := make(chan IdleSend, 2)
	ran := make(chan struct{}, 2)
	h := awakeHarness(t, func(ctx context.Context, in IdleSend) (string, func(), func(), string) {
		calls <- in
		return "turn-" + in.ThreadID, func() { ran <- struct{}{} }, nil, ""
	})
	h.write(t, g327Cron)
	var in IdleSend
	select {
	case in = <-calls:
	case <-time.After(5 * time.Second):
		t.Fatal("the builder was never called")
	}
	if in.ThreadID != "th5" || in.RowID != "th5--user-1" || in.ClaimID == "" || string(in.Frame) != g327Cron {
		t.Fatalf("build input %+v", in)
	}
	select {
	case <-ran:
	case <-time.After(5 * time.Second):
		t.Fatal("the turn never started")
	}
	h.waitGoTurn(t, "th5", "turn-th5")
	if !h.gen.Local("th5") {
		t.Fatal("the generation is not marked Node-less")
	}
	h.svc.crons.mu.Lock()
	o, ok := h.svc.crons.m["th5"]
	h.svc.crons.mu.Unlock()
	if !ok || o.gid == 0 || o.runID != "r1" || o.attempt != "a1" {
		t.Fatalf("cron owner %+v (%v)", o, ok)
	}
	h.noNodeMessage(t)
}

// TestG327AwakeSourcedNotTaken: the kill switch, a channel's source (with
// G329 off), a source the idle driver does not prepare, and a cron run's
// retry go to Node's handler unbuilt.
func TestG327AwakeSourcedNotTaken(t *testing.T) {
	t.Setenv("ALMA_NODE_AWAKE_CHANNEL", "1")
	retry := `{"type":"generate_response","data":{"threadId":"th5","model":"p1:m1","source":"cron","retryOfMessageId":"m1"}}`
	for _, c := range []struct {
		name, env, frame string
	}{
		{"kill switch", "1", g327Cron},
		{"channel", "", strings.Replace(g327Cron, `"source":"cron"`, `"source":"telegram"`, 1)},
		{"unknown source", "", strings.Replace(g327Cron, `"source":"cron"`, `"source":"mystery"`, 1)},
		{"cron retry", "", retry},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("ALMA_NODE_AWAKE_SOURCED", c.env)
			builds := make(chan struct{}, 1)
			h := awakeHarness(t, func(ctx context.Context, in IdleSend) (string, func(), func(), string) {
				builds <- struct{}{}
				return "", nil, nil, "unexpected"
			})
			h.write(t, c.frame)
			env := h.nextMessage(t)
			if env.ClaimID == "" || env.Payload != c.frame {
				t.Fatalf("envelope %+v", env)
			}
			select {
			case <-builds:
				t.Fatal("the builder was called")
			default:
			}
		})
	}
}

func TestG327AwakeSourcedRule(t *testing.T) {
	for frame, want := range map[string]bool{
		`{"data":{"userMessage":{"role":"user"}}}`:                                 true,
		`{"data":{"source":"cron","userMessage":{"role":"user"}}}`:                 true,
		`{"data":{"source":"goal","userMessage":{"role":"user"}}}`:                 true,
		`{"data":{"source":"discord","userMessage":{"role":"user"}}}`:              true, // G329
		`{"data":{"source":"discord","retryOfMessageId":"m1"}}`:                    false,
		`{"data":{"source":"steering-followup","userMessage":null}}`:               false,
		`{"data":{"source":"cron","replaceMessageId":"u0","userMessage":{"x":1}}}`: false,
		`{"data":{"source":"","retryOfMessageId":"m1"}}`:                           true,
		`{"data":{"source":null,"userMessage":{"role":"user"}}}`:                   true,
	} {
		var f clientFrame
		if err := json.Unmarshal([]byte(frame), &f); err != nil {
			t.Fatal(err)
		}
		if got := awakeSourced(f); got != want {
			t.Errorf("%s: %v, want %v", frame, got, want)
		}
	}
}
