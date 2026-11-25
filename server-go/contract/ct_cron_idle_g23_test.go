//go:build contract

package contract

import (
	"os"
	"strings"
	"testing"
	"time"
)

// G23: the cron CRUD of a lazy launch with no job. A fresh lazy server
// (no jobs.json) used to start Node for the first cron write or job read
// (the scheduler is started by Node's boot); now Go starts the scheduler
// and every route answers as before, Node down. Once Node is woken its op
// start adopts the scheduler (no reset): a job made while it was idle
// keeps its phase.
//
//	ALMA_GO_LAZY_NODE=1 ALMA_CT_LAZY_FRESH=1 CT_RUN='^TestCtCronIdleG23$' sh server-go/scripts/contract.sh go
func TestCtCronIdleG23(t *testing.T) {
	c := newClient(t)
	fresh := os.Getenv("ALMA_GO_LAZY_NODE") == "1" && os.Getenv("ALMA_CT_LAZY_FRESH") == "1"
	logPath := os.Getenv("ALMA_CT_SERVER_LOG")
	t.Run("CRUD", TestCtCronCRUD)
	t.Run("ScheduleForms", TestCtCronScheduleForms)
	t.Run("Validation", TestCtCronValidation)
	t.Run("ToggleWithoutEnabled", TestCtCronToggleWithoutEnabled)
	if t.Failed() {
		return
	}
	j := c.post("/api/cron/jobs", map[string]any{"name": uniq("ct g23 cron"), "scheduleType": "every", "schedule": "12h"}).Want(200).Obj()
	id := str(j["id"])
	defer c.del("/api/cron/jobs/" + esc(id))
	due := func() string {
		for _, v := range c.get("/api/cron/jobs").Want(200).Arr() {
			if dig(v, "id") == id {
				return str(dig(v, "nextRunAt"))
			}
		}
		return ""
	}
	d1 := due()
	if d1 == "" {
		t.Fatalf("job %s has no nextRunAt", id)
	}
	if fresh && logPath != "" {
		g21NoNode(t, logPath, "cron CRUD")
	}
	ctG22WakeNode(c)
	if fresh && logPath != "" {
		// Node's op start found the scheduler Go started and kept it.
		eventually(t, 30*time.Second, "Node's op start adopting the scheduler", func() bool {
			b, _ := os.ReadFile(logPath)
			return strings.Contains(string(b), "[CronService] Node started: the scheduler Go started is kept")
		})
	}
	if d2 := due(); d2 != d1 {
		t.Fatalf("the job's phase moved once Node started: %s, was %s", d2, d1)
	}
	if got := c.get("/api/cron/jobs/" + esc(id)).Want(200).Obj(); got["enabled"] != true || got["schedule"] != "12h" {
		t.Fatalf("job after the wake: %v", got)
	}
	c.del("/api/cron/jobs/" + esc(id)).Want(200)
}
