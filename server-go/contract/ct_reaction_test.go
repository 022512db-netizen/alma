//go:build contract

package contract

import "testing"

func TestReactionSet(t *testing.T) {
	c := newClient(t)
	// route: POST /api/reaction/set
	v := c.post("/api/reaction/set", map[string]any{}).Want(400).Obj()
	assertShape(t, "no emoji", v, obj{"success": false, "error": `Missing "emoji" field`})
	c.post("/api/reaction/set", map[string]any{"emoji": 5}).Want(400)
	c.post("/api/reaction/set", map[string]any{"emoji": ""}).Want(400)
	// No channel turn (Telegram) is waiting for a reaction: success is false.
	r := c.post("/api/reaction/set", map[string]any{"emoji": "👌", "messageId": 42}).Want(200).Obj()
	assertShape(t, "no pending reaction", r, obj{"success": false, "emoji": "👌"})
}
