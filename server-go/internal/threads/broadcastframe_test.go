package threads

import (
	"encoding/json"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// TestBroadcastFrameObjectData: a *jsonx.Object row (G7d's message_added of
// the turn's assistant row) reaches Node whole, in its key order; encoding/json
// alone wrote it as {} and the clients never saw the assistant row.
func TestBroadcastFrameObjectData(t *testing.T) {
	msg := jsonx.NewObject()
	msg.Set("role", "assistant")
	row := jsonx.NewObject()
	row.Set("id", "t1--a1")
	row.Set("threadId", "t1")
	row.Set("message", msg)
	got := string(broadcastFrame("message_added", row, nil))
	want := `{"type":"__alma_go","op":"broadcast","payload":{"type":"message_added","data":{"id":"t1--a1","threadId":"t1","message":{"role":"assistant"}}}}`
	if got != want {
		t.Fatalf("frame\n got %s\nwant %s", got, want)
	}
	for _, c := range []struct {
		data any
		want string
	}{
		{nil, `null`},
		{map[string]any{"id": "t1", "isGenerating": false}, `{"id":"t1","isGenerating":false}`},
		{json.RawMessage(`{"b":1,"a":2}`), `{"b":1,"a":2}`},
		{struct {
			ID string `json:"id"`
		}{"x"}, `{"id":"x"}`},
	} {
		var env struct {
			Payload struct {
				Data json.RawMessage `json:"data"`
			} `json:"payload"`
		}
		f := broadcastFrame("t", c.data, []string{"text"})
		if err := json.Unmarshal(f, &env); err != nil || string(env.Payload.Data) != c.want {
			t.Errorf("%T: data %s (err %v), want %s; frame %s", c.data, env.Payload.Data, err, c.want, f)
		}
	}
}
