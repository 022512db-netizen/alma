//go:build contract

package contract

import (
	"os"
	"testing"
	"time"
)

// G22: the schedulers of a lazy launch with a cron job and the heartbeat
// on (contract.sh CT_G22_SCHED=1 seeds jobs.json's ct-g22-sched, every
// 12 h, and settings.heartbeat {enabled, every 2 min} before boot). On a
// fresh lazy server Node stays down at boot: Go starts the cron scheduler
// (the job's interval phase is armed) and the heartbeat interval. The
// heartbeat's first tick, 2 min in, wakes Node and is Node's; Node's op
// start to the Go scheduler keeps its phase (no reset). On the other
// servers the same holds with Node started at boot:
//
//	CT_G22_SCHED=1 ALMA_GO_LAZY_NODE=1 ALMA_CT_LAZY_FRESH=1 CT_RUN='^TestCtG22Sched$' sh server-go/scripts/contract.sh go
func TestCtG22Sched(t *testing.T) {
	if os.Getenv("CT_G22_SCHED") != "1" {
		t.Skip("needs contract.sh's CT_G22_SCHED=1 seed")
	}
	c := newClient(t)
	fresh := os.Getenv("ALMA_GO_LAZY_NODE") == "1" && os.Getenv("ALMA_CT_LAZY_FRESH") == "1"
	logPath := os.Getenv("ALMA_CT_SERVER_LOG")
	cronReady(t, c)
	// The job's phase: GET /api/cron/jobs's nextRunAt (Go's route; the
	// refs resolve of a date range would ask Node).
	due := func() string {
		for _, v := range c.get("/api/cron/jobs").Want(200).Arr() {
			if dig(v, "id") == "ct-g22-sched" {
				return str(dig(v, "nextRunAt"))
			}
		}
		return ""
	}
	var d1 string
	eventually(t, 10*time.Second, "the seeded job's phase", func() bool { d1 = due(); return d1 != "" })
	st := c.get("/api/heartbeat/status").Want(200).Obj()
	if st["running"] != true || dig(st, "config", "enabled") != true {
		t.Fatalf("heartbeat status %v", st)
	}
	if fresh && logPath != "" {
		if st["lastHeartbeat"] != nil {
			t.Fatalf("a heartbeat before the first tick: %v", st)
		}
		g21NoNode(t, logPath, "schedulers")
	}
	// The first tick: Go's timer, 2 min after boot, sent to Node once it
	// started (the interval its start restarted would tick 2 min later).
	eventually(t, 180*time.Second, "a heartbeat", func() bool {
		return c.get("/api/heartbeat/status").Want(200).Obj()["lastHeartbeat"] != nil
	})
	ctG22WakeNode(c) // Node is up by now: its op starts were sent
	time.Sleep(2 * time.Second)
	if d2 := due(); d2 != d1 {
		t.Fatalf("the job's phase moved once Node started: %s, was %s", d2, d1)
	}
	if j := c.get("/api/cron/jobs/ct-g22-sched").Want(200).Obj(); j["enabled"] != true {
		t.Fatalf("job %v", j)
	}
}
