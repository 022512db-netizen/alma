package turns

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
)

// fakeEventPusher plays the bridge socket: pushed events and fences go into
// the run's op log, in order with the calls.
type fakeEventPusher struct {
	mu   sync.Mutex
	rb   *fakeTaskRun
	fail bool
}

func (p *fakeEventPusher) Broadcast(context.Context, string, any, []string) error { return nil }

func (p *fakeEventPusher) PushTaskEvent(_ context.Context, taskID, turnID string, event json.RawMessage) error {
	if p.fail {
		return errors.New("socket down")
	}
	var e struct{ Type string }
	_ = json.Unmarshal(event, &e)
	p.note("push:" + e.Type + "@" + taskID + "/" + turnID)
	return nil
}

func (p *fakeEventPusher) Fence(context.Context) error {
	p.note("fence")
	return nil
}

func (p *fakeEventPusher) note(s string) {
	p.rb.mu.Lock()
	p.rb.notes = append(p.rb.notes, noteAt{len(p.rb.ops), s})
	p.rb.mu.Unlock()
}

// opLog is the calls with the pushes and fences between them.
func opLog(f *fakeTaskRun) []string {
	calls := taskOps(f)
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	n := 0
	for i := 0; i <= len(calls); i++ {
		for n < len(f.notes) && f.notes[n].at == i {
			out = append(out, f.notes[n].s)
			n++
		}
		if i < len(calls) {
			out = append(out, calls[i])
		}
	}
	return out
}

func collapse(ops []string) string {
	var out []string
	for _, o := range ops {
		if len(out) == 0 || out[len(out)-1] != o {
			out = append(out, o)
		}
	}
	return strings.Join(out, " | ")
}

func TestTaskEventPush(t *testing.T) {
	for _, tc := range []struct {
		name      string
		eventPush bool
		env       string
		fail      bool
		pushed    bool
	}{
		{"pushed", true, "", false, true},
		{"older Node", false, "", false, false},
		{"kill switch", true, "1", false, false},
		{"push fails", true, "", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("ALMA_NODE_TASK_EVENT", tc.env)
			tr, rb, _ := taskRunTurn(t,
				sse(chunk(`{"role":"assistant","tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"echo","arguments":"{\"text\":\"hi\"}"}}]}`, ""),
					chunk(`{}`, "tool_calls"), usageChunk),
				sse(chunk(`{"role":"assistant","content":"all done"}`, ""), chunk(`{}`, "stop"), usageChunk),
			)
			p := &fakeEventPusher{rb: rb, fail: tc.fail}
			tr.r.Threads = p
			setup := taskRunSetup(t)
			setup.setup.EventPush = tc.eventPush
			out, handled, err := tr.runTask(context.Background(), setup, rb, "task1", taskFields("id", "task1"), false, "call0")
			if err != nil || !handled || !out.Success || string(out.Result) != `"all done"` {
				t.Fatalf("handled %v err %v out %+v", handled, err, out)
			}
			got := collapse(opLog(rb))
			calls := strings.Join(taskOps(rb), " | ")
			if !tc.pushed {
				// A failed push may leave one fence behind; nothing is pushed.
				if strings.Contains(got, "push:") || (!tc.fail && strings.Contains(got, "fence")) || !strings.Contains(calls, "event:tool=") {
					t.Fatalf("ops = %s", got)
				}
				return
			}
			if strings.Contains(calls, "event:") {
				t.Fatalf("an event went as a call: %s", calls)
			}
			// Every answered op after a push is fenced; the tool line is pushed
			// after its call and before the finish.
			want := "record | call:validate | call:tool"
			if !strings.HasPrefix(got, "record | ") || !strings.Contains(got, "push:tool@task1/turn1") || !strings.HasSuffix(got, "fence | finish | record") {
				t.Fatalf("ops = %s (want like %s ... push:tool | fence | finish | record)", got, want)
			}
			// Only finish and the last record come after every event: the
			// stream's events run alongside the tool calls (call:*), so a
			// delta may land after a call's fence and before the call.
			ops := strings.Split(got, " | ")
			for i, o := range ops {
				if (o == "finish" || o == "record") && i > 0 && strings.HasPrefix(ops[i-1], "push:") {
					t.Fatalf("%s right after a push, unfenced: %s", o, got)
				}
			}
		})
	}
}
