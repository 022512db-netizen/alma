package threads

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// G452: a send whose entry stays in Node wakes it saying why, without the
// client's own metadata key.
func TestG452EntryWakeWhy(t *testing.T) {
	r := idleRig(t, func(ctx context.Context, in IdleSend) (string, func(), func(), string) {
		t.Errorf("built a send whose entry stayed in Node: %+v", in)
		return "", nil, nil, "no"
	})
	c := r.dial()
	read(t, c)
	frame := strings.Replace(string(idleSendFrame("th1")), `"model"`, `"userMessageMetadata":{"secretKey":1},"model"`, 1)
	if err := c.Write(context.Background(), websocket.MessageText, []byte(frame)); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for r.demanded.Load() == nil && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if d, _ := r.demanded.Load().(string); d != "ws /ws/threads generate_response (given back: entry: message metadata)" {
		t.Fatalf("demand reason %q", d)
	}

	for why, want := range map[string]string{
		"":                      "entry",
		"source":                "entry: source",
		"message metadata: zz":  "entry: message metadata",
		"plugins may take part": "entry: plugins may take part",
		"user row":              "entry: user row",
	} {
		if got := entryWakeWhy(why); got != want {
			t.Errorf("entryWakeWhy(%q) = %q", why, got)
		}
	}
}
