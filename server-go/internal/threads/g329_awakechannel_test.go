package threads

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

const g329Telegram = `{"type":"generate_response","data":{"threadId":"th5","model":"p1:m1","userMessage":{"role":"user","parts":[{"type":"text","text":"hi from the bot"}]},"ephemeralContext":"[System: a Telegram chat]","source":"telegram"}}`

// TestG329AwakeChannel: with Node up, a channel bot's plain send (its
// string ephemeral context included) is entered in Go and run as a
// Node-less turn; Node's handler never sees it.
func TestG329AwakeChannel(t *testing.T) {
	for _, src := range []string{"telegram", "discord", "raft"} {
		t.Run(src, func(t *testing.T) {
			frame := strings.Replace(g329Telegram, `"source":"telegram"`, `"source":"`+src+`"`, 1)
			calls := make(chan IdleSend, 2)
			ran := make(chan struct{}, 2)
			h := awakeHarness(t, func(ctx context.Context, in IdleSend) (string, func(), func(), string) {
				calls <- in
				return "turn-" + in.ThreadID, func() { ran <- struct{}{} }, nil, ""
			})
			h.write(t, frame)
			var in IdleSend
			select {
			case in = <-calls:
			case <-time.After(5 * time.Second):
				t.Fatal("the builder was never called")
			}
			if in.ThreadID != "th5" || in.RowID != "th5--user-1" || in.ClaimID == "" || string(in.Frame) != frame {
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
			h.noNodeMessage(t)
		})
	}
}

// TestG329AwakeChannelNotTaken: the kill switch and a channel's retry go
// to Node's handler unbuilt; a channel's send the builder gives back goes
// to Node with the row Go wrote.
func TestG329AwakeChannelNotTaken(t *testing.T) {
	retry := `{"type":"generate_response","data":{"threadId":"th5","model":"p1:m1","userMessage":null,"retryOfMessageId":"m1","source":"telegram"}}`
	for _, c := range []struct {
		name, env, frame string
	}{
		{"kill switch", "1", g329Telegram},
		{"channel retry", "", retry},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("ALMA_NODE_AWAKE_CHANNEL", c.env)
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
	t.Run("given back", func(t *testing.T) {
		h := awakeHarness(t, func(ctx context.Context, in IdleSend) (string, func(), func(), string) {
			return "", nil, nil, "test: Node's"
		})
		h.write(t, g329Telegram)
		env := h.nextMessage(t)
		if env.ClaimID == "" || env.Payload != g329Telegram || env.Entered == nil || env.Entered.ID != "th5--user-1" {
			t.Fatalf("envelope %+v", env)
		}
	})
}

func TestG329AwakeChannelRule(t *testing.T) {
	for _, c := range []struct {
		frame, env string
		want       bool
	}{
		{`{"data":{"source":"telegram","userMessage":{"role":"user"}}}`, "", true},
		{`{"data":{"source":"telegram-group","userMessage":{"role":"user"}}}`, "", true},
		{`{"data":{"source":"weixin","userMessage":{"role":"user"}}}`, "", true},
		{`{"data":{"source":"lark","userMessage":{"role":"user"}}}`, "", true},
		{`{"data":{"source":"telegram","userMessage":{"role":"user"}}}`, "1", false},
		{`{"data":{"source":"telegram","userMessage":null,"regenerate":true}}`, "", false},
		{`{"data":{"source":"slack","userMessage":{"role":"user"}}}`, "", false},
	} {
		t.Setenv("ALMA_NODE_AWAKE_CHANNEL", c.env)
		var f clientFrame
		if err := json.Unmarshal([]byte(c.frame), &f); err != nil {
			t.Fatal(err)
		}
		if got := awakeSourced(f); got != c.want {
			t.Errorf("%s (%q): %v, want %v", c.frame, c.env, got, c.want)
		}
	}
}
