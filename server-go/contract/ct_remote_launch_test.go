//go:build contract

package contract

import "testing"

// POST /api/remote-launch writes settings.remoteLaunch keys the server owns
// (lastHostId, lastWindow) plus the user's openOnLaunch/clientOnly; invalid
// values are ignored, not rejected.

func remoteLaunchNow(t *testing.T, c *ctClient) map[string]any {
	t.Helper()
	s := c.get("/api/settings").Want(200).Obj()
	rl, _ := s["remoteLaunch"].(map[string]any)
	if rl == nil {
		rl = map[string]any{}
	}
	return rl
}

func TestCtRemoteLaunch(t *testing.T) {
	c := newClient(t)
	// patchRemoteLaunch writes into the stored settings row, which a fresh
	// server has only after a settings save: save an empty patch so the
	// test passes alone, not only after another test saved settings.
	c.put("/api/settings", map[string]any{}).Want(200)
	before := remoteLaunchNow(t, c)
	t.Cleanup(func() {
		restore := map[string]any{"lastHostId": before["lastHostId"]}
		for _, k := range []string{"lastWindow", "openOnLaunch", "clientOnly"} {
			if v, ok := before[k]; ok {
				restore[k] = v
			}
		}
		c.post("/api/remote-launch", restore)
	})

	// route: POST /api/remote-launch
	host := uniq("ct-host")
	r := c.post("/api/remote-launch", map[string]any{"lastHostId": host, "lastWindow": "remote", "openOnLaunch": "ask", "clientOnly": true}).Want(200).Obj()
	assertShape(t, "remote-launch", r, obj{"success": true})
	rl := remoteLaunchNow(t, c)
	if rl["lastHostId"] != host || rl["lastWindow"] != "remote" || rl["openOnLaunch"] != "ask" || rl["clientOnly"] != true {
		t.Fatalf("remoteLaunch after POST: %v", rl)
	}

	// Invalid values change nothing; an empty or non-string host clears it.
	c.post("/api/remote-launch", map[string]any{"lastWindow": "moon", "openOnLaunch": "never", "clientOnly": "yes"}).Want(200)
	rl = remoteLaunchNow(t, c)
	if rl["lastHostId"] != host || rl["lastWindow"] != "remote" || rl["openOnLaunch"] != "ask" || rl["clientOnly"] != true {
		t.Fatalf("invalid values were applied: %v", rl)
	}
	c.post("/api/remote-launch", map[string]any{"lastHostId": 42, "lastWindow": "local"}).Want(200)
	rl = remoteLaunchNow(t, c)
	if rl["lastHostId"] != nil || rl["lastWindow"] != "local" {
		t.Fatalf("lastHostId 42: %v", rl)
	}
	// A body that is not an object is an empty patch.
	c.post("/api/remote-launch", []any{1}).Want(200)
	c.post("/api/remote-launch", nil).Want(200)

	// A renderer's settings save keeps the server-owned keys.
	c.post("/api/remote-launch", map[string]any{"lastHostId": host}).Want(200)
	c.put("/api/settings", map[string]any{"remoteLaunch": map[string]any{"openOnLaunch": "local", "clientOnly": false, "lastHostId": "stale", "lastWindow": "remote"}}).Want(200)
	rl = remoteLaunchNow(t, c)
	if rl["lastHostId"] != host || rl["lastWindow"] != "local" || rl["openOnLaunch"] != "local" {
		t.Fatalf("settings PUT overwrote server-owned remoteLaunch keys: %v", rl)
	}
}
