package app

import (
	"encoding/json"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

func makeSteerMsg(id string, steering bool, state string) api.Message {
	extra := map[string]json.RawMessage{}
	if steering {
		extra["steering"] = json.RawMessage("true")
	}
	if state != "" {
		b, _ := json.Marshal(state)
		extra["steeringState"] = b
	}
	return api.Message{
		ID:       id,
		ThreadID: "t1",
		Message:  api.UIMessage{ID: id, Role: "user", Parts: []api.Part{{Type: "text", Text: "steer text"}}},
		Metadata: api.Meta{Extra: extra},
	}
}

func TestN1SteerDeliveryState(t *testing.T) {
	asst := api.Message{ID: "a2", ThreadID: "t1", Message: api.UIMessage{ID: "a2", Role: "assistant"}}

	// While generating with no reply after it -> queued.
	msgs := []api.Message{makeSteerMsg("u1", true, "")}
	if got := n1SteerDeliveryState(msgs, 0, true); got != "queued" {
		t.Fatalf("generating without state = %q, want queued", got)
	}
	// Legacy steer after generation ended without steeringState stays quiet.
	if got := n1SteerDeliveryState(msgs, 0, false); got != "" {
		t.Fatalf("legacy ended steer = %q, want empty", got)
	}
	// Explicit delivered state shows delivered.
	delivered := []api.Message{makeSteerMsg("u1", true, "delivered")}
	if got := n1SteerDeliveryState(delivered, 0, true); got != "delivered" {
		t.Fatalf("delivered = %q, want delivered", got)
	}
	// Explicit dropped state shows dropped while idle with no following assistant.
	dropped := []api.Message{makeSteerMsg("u1", true, "dropped")}
	if got := n1SteerDeliveryState(dropped, 0, false); got != "dropped" {
		t.Fatalf("dropped idle = %q, want dropped", got)
	}
	// Clicking "Send to model" starts a new turn -> flips dropped to delivered.
	if got := n1SteerDeliveryState(dropped, 0, true); got != "delivered" {
		t.Fatalf("dropped then generating = %q, want delivered", got)
	}
	// Once an assistant reply follows a dropped steer -> delivered.
	if got := n1SteerDeliveryState([]api.Message{dropped[0], asst}, 0, false); got != "delivered" {
		t.Fatalf("dropped then assistant = %q, want delivered", got)
	}
	// Normal non-steering user message has no status badge.
	normal := []api.Message{makeSteerMsg("u0", false, "")}
	if got := n1SteerDeliveryState(normal, 0, true); got != "" {
		t.Fatalf("normal user = %q, want empty", got)
	}
	// Optimistic bubbles and personalBusy forks do not show steering delivery status.
	opt := makeSteerMsg("optimistic-1", true, "queued")
	if got := n1SteerDeliveryState([]api.Message{opt}, 0, true); got != "" {
		t.Fatalf("optimistic steer = %q, want empty", got)
	}
	personal := makeSteerMsg("u-p1", true, "")
	personal.Metadata.Extra["personalBusy"] = json.RawMessage("true")
	if got := n1SteerDeliveryState([]api.Message{personal}, 0, true); got != "" {
		t.Fatalf("personalBusy = %q, want empty", got)
	}
}

func TestN1SteerStatusBadgeAndStoppedToast(t *testing.T) {
	a, _ := liveApp()
	a.current = "t1"
	p := theme.Light()
	ts := a.state("t1")
	ts.data = &api.ThreadWithMessages{
		Thread: api.Thread{ID: "t1"},
		Messages: []api.Message{
			makeSteerMsg("u-q", true, ""),
			makeSteerMsg("u-d", true, "delivered"),
			makeSteerMsg("u-s", true, "dropped"),
		},
	}

	for _, tc := range []struct {
		state string
		want  string
	}{
		{"queued", "Received · waiting for model"},
		{"delivered", "Sent to model"},
		{"dropped", "Stopped · not sent to model"},
	} {
		tt := ui.NewTester(func(c *ui.Context) { a.n1SteerStatusBadge(c, p, tc.state) }, 400, 80)
		tt.Frame()
		if _, ok := tt.Find(tc.want); !ok {
			t.Fatalf("state %q: badge text %q not found in %v", tc.state, tc.want, tt.Texts())
		}
	}

	// generation_stopped without unprocessed steers pushes no toast.
	a.handleEvent(api.Event{Type: "generation_stopped", Data: json.RawMessage(`{"threadId":"t1"}`)})
	if len(a.toasts) != 0 {
		t.Fatalf("expected 0 toasts without unprocessed steers, got %d", len(a.toasts))
	}

	// generation_stopped with unprocessedSteerCount > 0 pushes actionable toast.
	a.handleEvent(api.Event{Type: "generation_stopped", Data: json.RawMessage(`{"threadId":"t1","unprocessedSteerCount":2}`)})
	if len(a.toasts) != 1 {
		t.Fatalf("expected 1 toast, got %d", len(a.toasts))
	}
	toast := a.toasts[0]
	if toast.c2Key != "steer-stopped:t1" || toast.action == "" || toast.onAction == nil {
		t.Fatalf("unexpected toast: %+v", toast)
	}
}
