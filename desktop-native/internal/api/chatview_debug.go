package api

import (
	"context"
	"encoding/json"
	"time"

	"github.com/coder/websocket"
)

// CVDebugSSEFrame is one /ws/debug-sse frame: a raw SSE line the server
// read from a provider ("api"), injected into the stream ("injected"), or
// a delta tracker's note ("delta").
type CVDebugSSEFrame struct {
	Line   string `json:"line"`
	Source string `json:"source"`
}

// CVDebugSSE reads /ws/debug-sse until ctx is done or the socket closes,
// as sseDebugStore.connectSSEDebug does: no reconnect. onOpen runs once the
// socket is up, onFrame for each frame and onClose as it goes, all on the
// reading goroutine.
func (c *Client) CVDebugSSE(ctx context.Context, onOpen func(), onFrame func(CVDebugSSEFrame), onClose func()) {
	defer onClose()
	dctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	conn, _, err := websocket.Dial(dctx, c.WSURL("/ws/debug-sse"), nil)
	cancel()
	if err != nil {
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(16 << 20)
	onOpen()
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			return
		}
		var f CVDebugSSEFrame
		if json.Unmarshal(data, &f) != nil {
			continue
		}
		onFrame(f)
	}
}
