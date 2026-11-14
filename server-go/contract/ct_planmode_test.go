//go:build contract

package contract

import "testing"

func TestPlanModeEnterExit(t *testing.T) {
	c := newClient(t)
	// Plan mode is one process-wide flag: restore what was there.
	// route: GET /api/plan-mode
	before := c.get("/api/plan-mode").Want(200).Obj()
	assertShape(t, "plan-mode", before, obj{"active": "bool", "since": "string|null"})
	t.Cleanup(func() {
		if before["active"] == true {
			c.post("/api/plan-mode/enter", nil)
		} else {
			c.post("/api/plan-mode/exit", nil)
		}
	})

	// route: POST /api/plan-mode/exit
	c.post("/api/plan-mode/exit", nil).Want(200)
	off := c.get("/api/plan-mode").Want(200).Obj()
	assertShape(t, "off", off, obj{"active": false, "since": "null"})
	ex := c.post("/api/plan-mode/exit", nil).Want(200).Obj()
	assertShape(t, "exit while off", ex, obj{"active": false, "since": "null", "message": "Plan mode exited."})

	// route: POST /api/plan-mode/enter
	en := c.post("/api/plan-mode/enter", nil).Want(200).Obj()
	assertShape(t, "enter", en, obj{"active": true, "since": "string", "message": "Plan mode activated."})
	since := en["since"]
	// Entering again keeps the original since.
	en2 := c.post("/api/plan-mode/enter", map[string]any{}).Want(200).Obj()
	if en2["active"] != true || en2["since"] != since {
		t.Fatalf("re-enter: %v (since was %v)", en2, since)
	}
	on := c.get("/api/plan-mode").Want(200).Obj()
	assertShape(t, "on", on, obj{"active": true, "since": since})

	// Exiting reports when the mode had started, then clears it.
	ex = c.post("/api/plan-mode/exit", nil).Want(200).Obj()
	assertShape(t, "exit", ex, obj{"active": false, "since": since, "message": "Plan mode exited."})
	assertShape(t, "after exit", c.get("/api/plan-mode").Want(200).Obj(), obj{"active": false, "since": "null"})
}
