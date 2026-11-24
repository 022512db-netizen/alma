//go:build contract

package contract

import "testing"

// G22: GET /api/update/status with no native host is the headless
// getAppInfo(). A lazy Go server answers it while Node is idle; the answer
// must be the one Node gives once it is up (GET /api/plugins wakes it in a
// lazy run). Against Node or an eager Go server both come from Node.
func TestCtG22UpdateStatusIdle(t *testing.T) {
	c := newClient(t)
	first := c.get("/api/update/status").Want(200)
	assertShape(t, "idle status", first.Obj(), appInfoFallbackShape)
	c.get("/api/plugins").Want(200)
	second := c.get("/api/update/status").Want(200)
	if string(first.Body) != string(second.Body) {
		t.Fatalf("idle answer %s, Node's %s", first.Body, second.Body)
	}
}
