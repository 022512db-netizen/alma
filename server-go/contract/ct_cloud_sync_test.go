//go:build contract

package contract

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// Cloud sync (experimental) writes snapshot.json into a directory the OS is
// expected to sync. The test points it at a temp directory; the contract
// server runs on the same machine as the tests, so the file can be read.

var cloudSyncShape = obj{"enabled": "bool", "syncDir": "string", "lastSnapshotAt": "string|null"}

func TestCtCloudSync(t *testing.T) {
	c := newClient(t)

	// route: GET /api/cloud-sync/state
	before := c.get("/api/cloud-sync/state").Want(200).Obj()
	assertShape(t, "state", before, cloudSyncShape)
	t.Cleanup(func() {
		c.post("/api/cloud-sync/enable", map[string]any{"syncDir": before["syncDir"]})
		if before["enabled"] != true {
			c.post("/api/cloud-sync/disable", nil)
		}
	})

	// route: POST /api/cloud-sync/disable
	d := c.post("/api/cloud-sync/disable", nil).Want(200).Obj()
	assertShape(t, "disable", d, obj{"enabled": false, "syncDir": before["syncDir"], "lastSnapshotAt": "string|null"})

	// route: POST /api/cloud-sync/push-snapshot
	wantErr(t, c.post("/api/cloud-sync/push-snapshot", nil), 500, "Cloud sync is not enabled")

	// route: POST /api/cloud-sync/enable
	dir := filepath.Join(t.TempDir(), "sync", "nested")
	e := c.post("/api/cloud-sync/enable", map[string]any{"syncDir": "  " + dir + "  "}).Want(200).Obj()
	assertShape(t, "enable", e, obj{"enabled": true, "syncDir": dir, "lastSnapshotAt": "string|null"})
	// A blank syncDir keeps the current one.
	e = c.post("/api/cloud-sync/enable", map[string]any{"syncDir": "  "}).Want(200).Obj()
	if e["syncDir"] != dir {
		t.Fatalf("blank syncDir changed it: %v", e)
	}
	assertShape(t, "state after enable", c.get("/api/cloud-sync/state").Want(200).Obj(), obj{"enabled": true, "syncDir": dir, "lastSnapshotAt": "string|null"})

	assertShape(t, "push", c.post("/api/cloud-sync/push-snapshot", nil).Want(200).Obj(), obj{"success": true})
	st := c.get("/api/cloud-sync/state").Want(200).Obj()
	assertShape(t, "state after push", st, obj{"enabled": true, "syncDir": dir, "lastSnapshotAt": "string"})
	raw, err := os.ReadFile(filepath.Join(dir, "snapshot.json"))
	if err != nil {
		t.Fatalf("snapshot.json: %v", err)
	}
	var snap map[string]any
	if err := json.Unmarshal(raw, &snap); err != nil {
		t.Fatalf("snapshot.json: %v", err)
	}
	assertShape(t, "snapshot.json", snap, obj{"version": float64(1), "createdAt": st["lastSnapshotAt"], "settings": "object|null"})

	// Disabling keeps the directory and the last snapshot time.
	d = c.post("/api/cloud-sync/disable", nil).Want(200).Obj()
	assertShape(t, "disable after push", d, obj{"enabled": false, "syncDir": dir, "lastSnapshotAt": st["lastSnapshotAt"]})
	wantErr(t, c.post("/api/cloud-sync/push-snapshot", nil), 500, "Cloud sync is not enabled")
}
