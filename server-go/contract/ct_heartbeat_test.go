//go:build contract

package contract

import (
	"testing"
)

var heartbeatConfigShape = obj{
	"enabled": "bool", "intervalMinutes": "number", "activeHoursStart": "number", "activeHoursEnd": "number",
	"groupPatrol?": obj{"enabled": "bool", "cooldownMinutes": "number", "quietMinutes": "number", "maxGroupsPerTick": "number"},
}

// ctHeartbeatRestore puts the heartbeat config back (disabled) when the
// test ends. The PUT always writes a full config into settings.heartbeat,
// so a sandbox that never had one ends up with the defaults stored.
func ctHeartbeatRestore(t *testing.T, c *ctClient) map[string]any {
	t.Helper()
	before := c.get("/api/heartbeat/config").Want(200).Obj()
	t.Cleanup(func() {
		restore := map[string]any{}
		for k, v := range before {
			restore[k] = v
		}
		restore["enabled"] = false
		c.put("/api/heartbeat/config", restore)
	})
	return before
}

func TestCtHeartbeatConfig(t *testing.T) {
	c := newClient(t)
	ctHeartbeatRestore(t, c)

	// route: PUT /api/heartbeat/config
	// Never enable it here: an enabled heartbeat runs agent turns.
	got := c.put("/api/heartbeat/config", map[string]any{
		"enabled": false, "intervalMinutes": 45, "activeHoursStart": 9, "activeHoursEnd": 21,
	}).Want(200).Obj()
	assertShape(t, "PUT /api/heartbeat/config", got, heartbeatConfigShape)
	assertShape(t, "saved config", got, obj{"enabled": false, "intervalMinutes": 45.0, "activeHoursStart": 9.0, "activeHoursEnd": 21.0})

	// route: GET /api/heartbeat/config
	cfg := c.get("/api/heartbeat/config").Want(200).Obj()
	assertShape(t, "GET /api/heartbeat/config", cfg, heartbeatConfigShape)
	assertShape(t, "read back", cfg, obj{"intervalMinutes": 45.0, "activeHoursStart": 9.0, "activeHoursEnd": 21.0})

	// A partial PUT merges into the stored config.
	got = c.put("/api/heartbeat/config", map[string]any{"intervalMinutes": 60, "prompt": "ct prompt"}).Want(200).Obj()
	assertShape(t, "merged", got, obj{"enabled": false, "intervalMinutes": 60.0, "activeHoursStart": 9.0, "prompt": "ct prompt"})
	// groupPatrol is replaced, not deep-merged.
	got = c.put("/api/heartbeat/config", map[string]any{"groupPatrol": map[string]any{"enabled": false}}).Want(200).Obj()
	if gp, _ := got["groupPatrol"].(map[string]any); len(gp) != 1 || gp["enabled"] != false {
		t.Fatalf("groupPatrol after partial PUT: %v", got["groupPatrol"])
	}

	// route: GET /api/heartbeat/status
	st := c.get("/api/heartbeat/status").Want(200).Obj()
	assertShape(t, "GET /api/heartbeat/status", st, obj{"running": true, "lastHeartbeat": "null", "config": "object"})
	if dig(st, "config", "intervalMinutes") != 60.0 {
		t.Fatalf("status config: %v", st["config"])
	}
}
