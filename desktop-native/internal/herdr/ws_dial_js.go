package herdr

import (
	"net/http"

	"github.com/coder/websocket"
)

// wsDialOptions: a browser dials with its own WebSocket; there is no
// client to route it through.
func wsDialOptions(*http.Client) *websocket.DialOptions { return &websocket.DialOptions{} }
