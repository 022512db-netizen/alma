package threads

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

type fakeRunner struct {
	runs     chan string
	aborts   chan string
	activity chan string
}

func (r *fakeRunner) Run(turn json.RawMessage) { r.runs <- string(turn) }
func (r *fakeRunner) Abort(id string)          { r.aborts <- id }
func (r *fakeRunner) Activity(id string)       { r.activity <- id }
func (r *fakeRunner) Injected(string)          {}

// TestBridgeTurnOps covers B3's turn envelopes: turn_run / turn_aborted
// reach the runner, a Go broadcast reaches Node as op broadcast, and Fence
// returns once Node echoes it.
func TestBridgeTurnOps(t *testing.T) {
	conns := make(chan *websocket.Conn, 1)
	frames := make(chan map[string]any, 16)
	nodeSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		conns <- c
		for {
			_, data, err := c.Read(context.Background())
			if err != nil {
				return
			}
			var m map[string]any
			if json.Unmarshal(data, &m) != nil {
				t.Errorf("bad frame %s", data)
				continue
			}
			if m["op"] == "fence" {
				// Node echoes a fence once everything before it was handled.
				id, _ := m["id"].(string)
				b, _ := json.Marshal(envelope{Type: "__alma_go", Op: "fence", ID: id})
				_ = c.Write(context.Background(), websocket.MessageText, b)
			}
			frames <- m
		}
	}))
	defer nodeSrv.Close()

	svc := New(func() string { return "ws" + strings.TrimPrefix(nodeSrv.URL, "http") }, "s3cret", nil, nil, nil)
	runner := &fakeRunner{runs: make(chan string, 1), aborts: make(chan string, 1), activity: make(chan string, 1)}
	svc.Turns = runner
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go svc.Channel.RunUpstream(ctx)
	up := <-conns

	send(t, up, envelope{Type: "__alma_go", Op: "turn_run", Turn: json.RawMessage(`{"turnId":"t1","kind":"go"}`)})
	select {
	case got := <-runner.runs:
		if !strings.Contains(got, `"turnId":"t1"`) {
			t.Fatalf("run = %s", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no turn_run")
	}
	send(t, up, envelope{Type: "__alma_go", Op: "turn_activity", TurnID: "t1"})
	select {
	case got := <-runner.activity:
		if got != "t1" {
			t.Fatalf("activity = %s", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no turn_activity")
	}
	send(t, up, envelope{Type: "__alma_go", Op: "turn_aborted", TurnID: "t1"})
	select {
	case got := <-runner.aborts:
		if got != "t1" {
			t.Fatalf("abort = %s", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no turn_aborted")
	}

	if err := svc.Channel.WaitUpstream(ctx); err != nil {
		t.Fatal(err)
	}
	if err := svc.Broadcast(ctx, "message_delta", map[string]any{"threadId": "th", "deltas": []any{}}, []string{"text"}); err != nil {
		t.Fatal(err)
	}
	fctx, fcancel := context.WithTimeout(ctx, 5*time.Second)
	defer fcancel()
	if err := svc.Fence(fctx); err != nil {
		t.Fatalf("fence: %v", err)
	}
	b := <-frames
	if b["op"] != "broadcast" || b["type"] != "__alma_go" {
		t.Fatalf("broadcast frame = %v", b)
	}
	payload, _ := b["payload"].(map[string]any)
	if payload["type"] != "message_delta" || b["partTypes"].([]any)[0] != "text" {
		t.Fatalf("broadcast payload = %v", b)
	}
	if f := <-frames; f["op"] != "fence" {
		t.Fatalf("second frame = %v", f)
	}
}
