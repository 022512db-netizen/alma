package herdr

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// A resend stops a working agent, asks for the rewind again while the
// host still sees it busy, then sends once the reopened agent is ready.
func TestResendWaitsForBusyAndNotReady(t *testing.T) {
	var mu sync.Mutex
	var calls []string
	rewinds, prompts := 0, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		defer mu.Unlock()
		enc := json.NewEncoder(w)
		switch r.URL.Path {
		case "/api/herdr/rewind":
			rewinds++
			calls = append(calls, "rewind:"+body["mode"].(string))
			if rewinds < 3 {
				_ = enc.Encode(map[string]any{"error": map[string]any{"code": "agent_busy", "message": "busy"}})
				return
			}
			_ = enc.Encode(map[string]any{"ok": true, "text": "fix the bug"})
		case "/api/herdr/rpc":
			m := body["method"].(string)
			calls = append(calls, m)
			if m == "agent.prompt" {
				prompts++
				switch prompts {
				case 1:
					_ = enc.Encode(map[string]any{"error": map[string]any{"code": "agent_not_ready", "message": "warming up"}})
					return
				case 2:
					_ = enc.Encode(map[string]any{"error": map[string]any{"code": "unavailable", "message": "terminal is still starting"}})
					return
				}
			}
			_ = enc.Encode(map[string]any{"result": map[string]any{}})
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	b := NewChatBackend("local", srv.URL)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	res, err := b.RewindForResend(ctx, "p1", "m1", true)
	if err != nil || res.Text != "fix the bug" {
		t.Fatalf("rewind = %+v, %v", res, err)
	}
	if err := b.PromptWhenReady(ctx, "p1", res.Text); err != nil {
		t.Fatalf("prompt: %v", err)
	}
	want := []string{"pane.send_keys", "rewind:conversation", "rewind:conversation", "rewind:conversation", "agent.prompt", "agent.prompt", "agent.prompt"}
	if len(calls) != len(want) {
		t.Fatalf("calls = %v, want %v", calls, want)
	}
	for i := range want {
		if calls[i] != want[i] {
			t.Fatalf("calls = %v, want %v", calls, want)
		}
	}
}

// Any other refusal comes back at once, as its sentence.
func TestResendOtherErrorsAtOnce(t *testing.T) {
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n++
		_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": "message_not_found", "message": "x"}})
	}))
	defer srv.Close()
	b := NewChatBackend("local", srv.URL)
	_, err := b.RewindForResend(context.Background(), "p1", "m1", false)
	if err == nil || RewindBusy(err) || err.Error() != RewindErrorMessage("message_not_found", "x") || n != 1 {
		t.Fatalf("err = %v after %d calls", err, n)
	}
}

// A busy agent that never settles gives up after ResendWait.
func TestResendGivesUp(t *testing.T) {
	old := ResendWait
	ResendWait = 800 * time.Millisecond
	defer func() { ResendWait = old }()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": "agent_busy", "message": "busy"}})
	}))
	defer srv.Close()
	b := NewChatBackend("local", srv.URL)
	start := time.Now()
	_, err := b.RewindForResend(context.Background(), "p1", "m1", false)
	if !RewindBusy(err) || time.Since(start) > 5*time.Second {
		t.Fatalf("err = %v after %v", err, time.Since(start))
	}
}

// Stop presses Esc again while the screen still shows the agent at work (a
// menu or vim's insert mode took the first), and no more once it stopped.
// An Esc that never reached the host is an error (Discord: tuantuantrader).
func TestStopTurnPressesEscAgainWhileItWorks(t *testing.T) {
	old := StopLooks
	StopLooks = []time.Duration{5 * time.Millisecond, 5 * time.Millisecond}
	defer func() { StopLooks = old }()
	const working = "✻ Onioning… (22s · ↓ 767 tokens)\n\n────\n❯ \n────"
	const idle = "✻ Sautéed for 2s · done 11:01 PM\n\n────\n❯ \n────"
	for name, c := range map[string]struct {
		stopsAt, want int
		fail          bool
	}{
		"the first is enough": {stopsAt: 1, want: 1},
		"the second stops it": {stopsAt: 2, want: 2},
		"it never stops":      {stopsAt: 99, want: 3},
		"the host refuses":    {want: 1, fail: true},
	} {
		escs := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			enc := json.NewEncoder(w)
			if body["method"] == "pane.send_keys" {
				escs++
				if c.fail {
					_ = enc.Encode(map[string]any{"error": map[string]any{"message": "no such pane"}})
					return
				}
				_ = enc.Encode(map[string]any{"result": map[string]any{}})
				return
			}
			screen := working
			if escs >= c.stopsAt {
				screen = idle
			}
			_ = enc.Encode(map[string]any{"result": map[string]any{"read": map[string]any{"text": screen}}})
		}))
		err := NewChatBackend("local", srv.URL).StopTurn(context.Background(), "p1")
		srv.Close()
		if escs != c.want || (err != nil) != c.fail {
			t.Errorf("%s: %d Escs, want %d; err %v", name, escs, c.want, err)
		}
	}
}
