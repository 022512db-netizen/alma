package nodebridge

import (
	"io"
	"net/http"
	"os"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// G8: /ws/settings and /ws/providers are Go's hubs with no upstream to
// Node. What Node still broadcasts on them (its own routes, a plugin
// provider registering, a Node-internal settings write, the plugin
// lifecycle frames on /ws/settings) it POSTs here as the frame it would
// have sent, byte for byte; Go sends those bytes to its clients.

// SyncBroadcastPath is where Node hands Go a /ws/settings or /ws/providers
// frame: {channel: "settings"|"providers", message: "<frame>"}.
const SyncBroadcastPath = "/__alma_go/sync-broadcast"

// SyncHubsOwned reports whether Go's /ws/settings and /ws/providers hubs
// stand alone (no Node upstream). ALMA_NODE_GEN_SETTINGS_WS=1 or
// ALMA_NODE_GEN_OWNER=1 restores the upstream: Node broadcasts to it, and
// is not told where Go is.
func SyncHubsOwned() bool {
	return os.Getenv("ALMA_NODE_GEN_SETTINGS_WS") != "1" && os.Getenv("ALMA_NODE_GEN_OWNER") != "1"
}

// ServeSyncBroadcast answers Node's frame (secret already checked): send
// returns false for a channel Go does not serve (404).
func ServeSyncBroadcast(w http.ResponseWriter, r *http.Request, send func(channel string, msg []byte) bool) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 256<<20))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	v, err := jsonx.Parse(body)
	o, _ := jsonx.AsObject(v)
	if err != nil || o == nil {
		http.Error(w, "bad body", http.StatusBadRequest)
		return
	}
	channel, _ := o.Val("channel").(string)
	msg, ok := o.Val("message").(string)
	if !ok {
		http.Error(w, "bad body", http.StatusBadRequest)
		return
	}
	if !send(channel, []byte(msg)) {
		http.Error(w, "no such channel", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"ok":true}`))
}
