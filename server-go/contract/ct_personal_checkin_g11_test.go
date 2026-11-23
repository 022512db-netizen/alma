//go:build contract

package contract

import (
	"encoding/json"
	"fmt"
	"sort"
	"testing"
	"time"
)

// G11: the personal agent's check-in routine (syncCheckIn) runs its cron
// steps (listJobs, addJob, updateJob, removeJob) against the scheduler. In
// Go mode they go straight to Go's cron service; with
// ALMA_NODE_GEN_PERSONAL_HOST=1 they go through Node's personal host.
// Proactive on adds one routine for the main thread, a new main thread moves
// it, proactive off removes it. Golden: testdata/personal-checkin-g11.golden.txt.
func TestCtPersonalCheckInG11(t *testing.T) {
	c := newClient(t)
	main := ctPersonalMain(t, c) // proactive off
	ids := map[string]string{main: "<main>"}
	checkIns := func() []map[string]any {
		var out []map[string]any
		for _, v := range c.get("/api/cron/jobs").Want(200).Arr() {
			j, _ := v.(map[string]any)
			if p, _ := j["payload"].(map[string]any); p != nil && p["personalCheckIn"] == true {
				out = append(out, j)
			}
		}
		return out
	}
	var lines []string
	snap := func(step string) {
		js := checkIns()
		lines = append(lines, fmt.Sprintf("%s: %d routine(s)", step, len(js)))
		for _, j := range js {
			p := j["payload"].(map[string]any)
			keys := make([]string, 0, len(p))
			for k := range p {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			tid, _ := p["threadId"].(string)
			if ids[tid] != "" {
				tid = ids[tid]
			}
			b, _ := json.Marshal(map[string]any{"name": j["name"], "scheduleType": j["scheduleType"], "schedule": j["schedule"],
				"executionMode": j["executionMode"], "enabled": j["enabled"], "payloadKeys": keys, "threadId": tid,
				"systemEvent": p["systemEvent"] != nil})
			lines = append(lines, "  "+string(b))
		}
	}
	wait := func(what string, fn func([]map[string]any) bool) {
		eventually(t, 10*time.Second, what, func() bool { return fn(checkIns()) })
	}
	snap("proactive off")

	ctPersonalSettings(t, c, map[string]any{"proactive": true})
	wait("a check-in routine for the main thread", func(js []map[string]any) bool {
		return len(js) == 1 && js[0]["payload"].(map[string]any)["threadId"] == main
	})
	snap("proactive on")

	next := str(ctThread(t, c, nil)["id"])
	ids[next] = "<next>"
	c.put("/api/personal/main", map[string]any{"threadId": next}).Want(200)
	c.put("/api/personal/settings", map[string]any{"proactive": true}).Want(200)
	wait("the routine to follow the new main thread", func(js []map[string]any) bool {
		return len(js) == 1 && js[0]["payload"].(map[string]any)["threadId"] == next
	})
	snap("new main")

	c.put("/api/personal/settings", map[string]any{"proactive": false}).Want(200)
	wait("the routine to go", func(js []map[string]any) bool { return len(js) == 0 })
	snap("proactive off again")
	goldenCompare(t, "personal-checkin-g11.golden.txt", lines)
}
