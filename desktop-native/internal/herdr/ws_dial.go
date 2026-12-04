//go:build !js

package herdr

import (
	"net/http"

	"github.com/coder/websocket"
)

// wsDialOptions dials through c (a tailnet or relay-bound client).
func wsDialOptions(c *http.Client) *websocket.DialOptions {
	return &websocket.DialOptions{HTTPClient: c}
}
