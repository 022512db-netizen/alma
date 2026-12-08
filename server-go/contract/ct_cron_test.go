//go:build contract

package contract

import (
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

var cronJobShape = obj{
	"id": "string", "name": "string", "scheduleType": "string", "schedule": "string",
	"executionMode": "string", "payload": "object", "enabled": "bool",
	"createdAt": "string", "updatedAt": "string", "lastRunAt": "string|null",
	"lastRunResult": "string|null", "runCount": "number",
}

var cronRunShape = obj{
	"id": "string", "jobId": "string", "startedAt": "string", "completedAt": "string|null",
	"result": "string|null", "error": "string|null",
}

// cronReady waits until the cron service (started after the server
// listens) answers: before that every route but the list returns 503.
func cronReady(t *testing.T, c *ctClient) {
	t.Helper()
	eventually(t, 20*time.Second, "cron service started", func() bool {
		return c.get("/api/cron/jobs/"+uniq("probe")).Status == 404
	})
}

// ctCronJob creates a cron job and removes it when the test ends.
func ctCronJob(t *testing.T, c *ctClient, body map[string]any) map[string]any {
	t.Helper()
	j := c.post("/api/cron/jobs", body).Want(200).Obj()
	id := str(j["id"])
	t.Cleanup(func() { c.del("/api/cron/jobs/" + esc(id)) })
	return j
}

func TestCtCronCRUD(t *testing.T) {
	c := newClient(t)
	cronReady(t, c)
	name := uniq("ct cron")
	// route: POST /api/cron/jobs
	j := ctCronJob(t, c, map[string]any{
		"name": name, "scheduleType": "every", "schedule": "1h",
		"payload": map[string]any{"agentTurn": "do it", "model": "p:m"},
	})
	assertShape(t, "POST /api/cron/jobs", j, cronJobShape)
	assertShape(t, "new job", j, obj{
		"name": name, "scheduleType": "every", "schedule": "1h", "executionMode": "isolated",
		"enabled": true, "lastRunAt": "null", "lastRunResult": "null", "runCount": 0.0,
		"payload": obj{"agentTurn": "do it", "model": "p:m"},
	})
	if _, ok := j["payload"].(map[string]any)["timezone"]; ok {
		t.Fatalf("an every job gets no default timezone: %v", j["payload"])
	}
	id := str(j["id"])

	// route: GET /api/cron/jobs
	list := c.get("/api/cron/jobs").Want(200).Arr()
	assertShape(t, "GET /api/cron/jobs", list, arr{cronJobShape})
	found := false
	for _, x := range list {
		found = found || dig(x, "id") == id
	}
	if !found {
		t.Fatalf("GET /api/cron/jobs lacks %s", id)
	}

	// route: GET /api/cron/jobs/:id
	got := c.get("/api/cron/jobs/" + esc(id)).Want(200).Obj()
	assertShape(t, "GET /api/cron/jobs/:id", got, cronJobShape)
	if got["name"] != name {
		t.Fatalf("GET job: %v", got)
	}

	// route: PUT /api/cron/jobs/:id
	upd := c.put("/api/cron/jobs/"+esc(id), map[string]any{
		"name": name + " 2", "schedule": "2h", "executionMode": "main", "enabled": false,
		"payload": map[string]any{"systemEvent": "evt", "timeoutSeconds": 60},
	}).Want(200).Obj()
	assertShape(t, "PUT /api/cron/jobs/:id", upd, cronJobShape)
	// The payload deep-merges.
	assertShape(t, "updated job", upd, obj{
		"name": name + " 2", "schedule": "2h", "executionMode": "main", "enabled": false,
		"payload": obj{"agentTurn": "do it", "model": "p:m", "systemEvent": "evt", "timeoutSeconds": 60.0},
	})
	// timeoutSeconds: null clears it.
	upd = c.put("/api/cron/jobs/"+esc(id), map[string]any{"payload": map[string]any{"timeoutSeconds": nil}}).Want(200).Obj()
	if _, ok := upd["payload"].(map[string]any)["timeoutSeconds"]; ok {
		t.Fatalf("timeoutSeconds:null did not clear: %v", upd["payload"])
	}
	if c.get("/api/cron/jobs/" + esc(id)).Want(200).Obj()["name"] != name+" 2" {
		t.Fatalf("PUT did not persist")
	}
	// Switching to a cron schedule stamps the local timezone.
	upd = c.put("/api/cron/jobs/"+esc(id), map[string]any{"scheduleType": "cron", "schedule": "0 0 1 1 *"}).Want(200).Obj()
	if str(dig(upd, "payload", "timezone")) == "" {
		t.Fatalf("cron schedule without timezone: %v", upd["payload"])
	}

	// route: POST /api/cron/jobs/:id/toggle
	tg := c.post("/api/cron/jobs/"+esc(id)+"/toggle", map[string]any{"enabled": true}).Want(200).Obj()
	assertShape(t, "toggle", tg, cronJobShape)
	if tg["enabled"] != true || c.get("/api/cron/jobs/" + esc(id)).Want(200).Obj()["enabled"] != true {
		t.Fatalf("toggle on: %v", tg)
	}
	if c.post("/api/cron/jobs/"+esc(id)+"/toggle", map[string]any{"enabled": false}).Want(200).Obj()["enabled"] != false {
		t.Fatalf("toggle off")
	}

	// route: DELETE /api/cron/jobs/:id
	assertShape(t, "DELETE", c.del("/api/cron/jobs/"+esc(id)).Want(200).Obj(), obj{"removed": true})
	assertShape(t, "DELETE again", c.del("/api/cron/jobs/"+esc(id)).Want(200).Obj(), obj{"removed": false})
	c.get("/api/cron/jobs/" + esc(id)).Want(404)
}

func TestCtCronScheduleForms(t *testing.T) {
	c := newClient(t)
	cronReady(t, c)
	// route: POST /api/cron/jobs
	before := time.Now()
	at := ctCronJob(t, c, map[string]any{"name": uniq("ct at"), "scheduleType": "at", "schedule": "2h", "enabled": false})
	// A relative "at" becomes an absolute ISO time.
	when, err := time.Parse(time.RFC3339Nano, str(at["schedule"]))
	if err != nil {
		t.Fatalf("at schedule %q is not ISO: %v", at["schedule"], err)
	}
	if d := when.Sub(before); d < 119*time.Minute || d > 121*time.Minute {
		t.Fatalf("at 2h resolved to %s (in %s)", when, d)
	}
	if at["enabled"] != false {
		t.Fatalf("enabled:false ignored")
	}
	abs := "2099-01-01T00:00:00.000Z"
	if a2 := ctCronJob(t, c, map[string]any{"name": uniq("ct at"), "scheduleType": "at", "schedule": abs, "enabled": false}); a2["schedule"] != abs {
		t.Fatalf("absolute at schedule rewritten: %v", a2["schedule"])
	}
	cr := ctCronJob(t, c, map[string]any{"name": uniq("ct cron"), "scheduleType": "cron", "schedule": "0 9 * * 1", "enabled": false})
	if str(dig(cr, "payload", "timezone")) == "" {
		t.Fatalf("cron job without default timezone: %v", cr["payload"])
	}
	tz := ctCronJob(t, c, map[string]any{"name": uniq("ct cron"), "scheduleType": "cron", "schedule": "0 9 * * 1", "enabled": false,
		"payload": map[string]any{"timezone": "Asia/Tokyo"}})
	if dig(tz, "payload", "timezone") != "Asia/Tokyo" {
		t.Fatalf("explicit timezone replaced: %v", tz["payload"])
	}
	// The relative "at" form also applies on PUT.
	upd := c.put("/api/cron/jobs/"+esc(str(at["id"])), map[string]any{"schedule": "1d"}).Want(200).Obj()
	if _, err := time.Parse(time.RFC3339Nano, str(upd["schedule"])); err != nil {
		t.Fatalf("PUT at 1d: schedule %q", upd["schedule"])
	}
}

func TestCtCronValidation(t *testing.T) {
	c := newClient(t)
	cronReady(t, c)
	// route: POST /api/cron/jobs
	cases := []struct {
		body map[string]any
		err  string
	}{
		{map[string]any{"name": "x", "scheduleType": "every", "schedule": "soon"}, "Invalid interval: soon"},
		{map[string]any{"name": "x", "scheduleType": "every", "schedule": "30d"}, "Interval must be a positive duration within the native timer limit"},
		{map[string]any{"name": "x", "scheduleType": "every", "schedule": "1h", "payload": map[string]any{"deliveryPlatform": "slack"}}, "deliveryPlatform must be telegram, discord, weixin, feishu or lark"},
		{map[string]any{"name": "x", "scheduleType": "every", "schedule": "1h", "payload": map[string]any{"timeoutSeconds": 5}}, "timeoutSeconds must be 0 (no limit) or a whole number of seconds from 30 to"},
		{map[string]any{"name": "x", "scheduleType": "every", "schedule": "1h", "payload": map[string]any{"timeoutSeconds": 45.5}}, "timeoutSeconds must be"},
	}
	for _, tc := range cases {
		r := c.post("/api/cron/jobs", tc.body)
		if r.Status == 200 {
			c.del("/api/cron/jobs/" + esc(str(r.Obj()["id"])))
		}
		r.Want(400)
		if e := str(r.Obj()["error"]); !strings.HasPrefix(e, tc.err) {
			t.Fatalf("POST %v: error %q, want prefix %q", tc.body, e, tc.err)
		}
	}
	j := ctCronJob(t, c, map[string]any{"name": uniq("ct cron"), "scheduleType": "every", "schedule": "1h", "enabled": false})
	id := str(j["id"])
	// route: PUT /api/cron/jobs/:id
	for _, tc := range []struct {
		body map[string]any
		err  string
	}{
		{map[string]any{"schedule": "whenever"}, "Invalid interval: whenever"},
		{map[string]any{"payload": map[string]any{"deliveryPlatform": "sms"}}, "deliveryPlatform must be telegram, discord, weixin, feishu or lark"},
		{map[string]any{"payload": map[string]any{"timeoutSeconds": -1}}, "timeoutSeconds must be"},
	} {
		if e := str(c.put("/api/cron/jobs/"+esc(id), tc.body).Want(400).Obj()["error"]); !strings.HasPrefix(e, tc.err) {
			t.Fatalf("PUT %v: %q", tc.body, e)
		}
	}
	// A rejected PUT changes nothing.
	if c.get("/api/cron/jobs/" + esc(id)).Want(200).Obj()["schedule"] != "1h" {
		t.Fatalf("rejected PUT changed the job")
	}
	// timeoutSeconds 0 (no limit) is valid.
	c.put("/api/cron/jobs/"+esc(id), map[string]any{"payload": map[string]any{"timeoutSeconds": 0}}).Want(200)

	missing := uniq("nope")
	// route: GET /api/cron/jobs/:id
	if c.get("/api/cron/jobs/" + missing).Want(404).Obj()["error"] != "Job not found" {
		t.Fatalf("GET unknown")
	}
	if c.put("/api/cron/jobs/"+missing, map[string]any{"name": "x"}).Want(404).Obj()["error"] != "Job not found" {
		t.Fatalf("PUT unknown")
	}
	// route: POST /api/cron/jobs/:id/toggle
	if c.post("/api/cron/jobs/"+missing+"/toggle", map[string]any{"enabled": true}).Want(404).Obj()["error"] != "Job not found" {
		t.Fatalf("toggle unknown")
	}
	// route: DELETE /api/cron/jobs/:id
	assertShape(t, "DELETE unknown", c.del("/api/cron/jobs/"+missing).Want(200).Obj(), obj{"removed": false})
	// route: POST /api/cron/jobs/:id/run
	if c.post("/api/cron/jobs/"+missing+"/run", nil).Want(400).Obj()["error"] != "Job "+missing+" not found" {
		t.Fatalf("run unknown")
	}
	// route: GET /api/cron/jobs/:id/runs
	if n := len(c.get("/api/cron/jobs/" + missing + "/runs").Want(200).Arr()); n != 0 {
		t.Fatalf("runs of unknown job: %d", n)
	}
}

func TestCtCronToggleWithoutEnabled(t *testing.T) {
	c := newClient(t)
	cronReady(t, c)
	j := ctCronJob(t, c, map[string]any{"name": uniq("ct cron"), "scheduleType": "every", "schedule": "1h", "enabled": false})
	// route: POST /api/cron/jobs/:id/toggle
	// Toggle needs a boolean `enabled`; the job is left as it was.
	for _, body := range []any{map[string]any{}, map[string]any{"enabled": "true"}, nil} {
		wantErr(t, c.post("/api/cron/jobs/"+esc(str(j["id"]))+"/toggle", body), 400, "enabled (boolean) is required")
	}
	if got := c.get("/api/cron/jobs/" + esc(str(j["id"]))).Want(200).Obj()["enabled"]; got != false {
		t.Fatalf("enabled after rejected toggles = %v", got)
	}
}

func TestCtCronRunMainFailure(t *testing.T) {
	c := newClient(t)
	cronReady(t, c)
	missingThread := uniq("no-thread")
	j := ctCronJob(t, c, map[string]any{
		"name": uniq("ct cron"), "scheduleType": "every", "schedule": "1h", "executionMode": "main", "enabled": false,
		"payload": map[string]any{"threadId": missingThread, "systemEvent": "x"},
	})
	id := str(j["id"])
	// route: POST /api/cron/jobs/:id/run
	// A run that fails still answers ok; the failure is in the run record.
	assertShape(t, "run", c.post("/api/cron/jobs/"+esc(id)+"/run", nil).Want(200).Obj(), obj{"ok": true})

	// route: GET /api/cron/jobs/:id/runs
	runs := c.get("/api/cron/jobs/" + esc(id) + "/runs").Want(200).Arr()
	assertShape(t, "runs", runs, arr{cronRunShape})
	if len(runs) != 1 {
		t.Fatalf("runs: %v", runs)
	}
	want := "Thread " + missingThread + " not found"
	assertShape(t, "failed run", runs[0], obj{"jobId": id, "completedAt": "string", "result": "null", "error": want})
	job := c.get("/api/cron/jobs/" + esc(id)).Want(200).Obj()
	assertShape(t, "job after run", job, obj{"runCount": 1.0, "lastRunAt": "string", "lastRunResult": want})

	// Runs are newest first and limited.
	c.post("/api/cron/jobs/"+esc(id)+"/run", nil).Want(200)
	runs = c.get("/api/cron/jobs/" + esc(id) + "/runs").Want(200).Arr()
	if len(runs) != 2 || str(dig(runs, 0, "startedAt")) < str(dig(runs, 1, "startedAt")) {
		t.Fatalf("runs not newest-first: %v", runs)
	}
	if n := len(c.get("/api/cron/jobs/" + esc(id) + "/runs?limit=1").Want(200).Arr()); n != 1 {
		t.Fatalf("limit=1 gave %d", n)
	}
	// Run history survives the job's removal.
	c.del("/api/cron/jobs/" + esc(id)).Want(200)
	if n := len(c.get("/api/cron/jobs/" + esc(id) + "/runs").Want(200).Arr()); n != 2 {
		t.Fatalf("runs after removal: %d, want 2", n)
	}
}

func TestCtCronRunIsolated(t *testing.T) {
	c := newClient(t)
	cronReady(t, c)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	marker := uniq("cron-turn")
	llm.On(mockllm.MatchUserText(marker), mockllm.Reply{Text: "cron says hi " + marker})
	ws := wsDial(t, "/ws/threads")
	name := uniq("ct cron")
	j := ctCronJob(t, c, map[string]any{
		"name": name, "scheduleType": "every", "schedule": "1h", "enabled": false,
		"payload": map[string]any{"agentTurn": "please " + marker, "model": model},
	})
	id := str(j["id"])

	mark := ws.mark()
	// Remove the run's hidden thread (titled "⏰ Cron: <name>") at the end.
	t.Cleanup(func() {
		seen := map[string]bool{}
		for _, m := range ws.since(mark) {
			tid := str(dig(m, "data", "threadId"))
			if tid == "" || seen[tid] {
				continue
			}
			seen[tid] = true
			r := c.get("/api/threads/" + esc(tid))
			if r.Status == 200 && strings.Contains(string(r.Body), "⏰ Cron: "+name) {
				c.del("/api/threads/" + esc(tid))
			}
		}
	})
	// route: POST /api/cron/jobs/:id/run
	assertShape(t, "run", c.post("/api/cron/jobs/"+esc(id)+"/run", nil).Want(200).Obj(), obj{"ok": true})
	// route: WS /ws/threads
	ws.waitFor(mark, 10*time.Second, "cron_state_changed", isType("cron_state_changed"))

	// route: GET /api/cron/jobs/:id/runs
	var run map[string]any
	eventually(t, 60*time.Second, "the isolated run to complete", func() bool {
		runs := c.get("/api/cron/jobs/" + esc(id) + "/runs").Want(200).Arr()
		if len(runs) == 1 && dig(runs, 0, "completedAt") != nil {
			run = runs[0].(map[string]any)
			return true
		}
		return false
	})
	assertShape(t, "isolated run", run, cronRunShape)
	if run["error"] != nil || !strings.Contains(str(run["result"]), "cron says hi "+marker) {
		t.Fatalf("isolated run: %v", run)
	}
	job := c.get("/api/cron/jobs/" + esc(id)).Want(200).Obj()
	if job["runCount"] != 1.0 || !strings.Contains(str(job["lastRunResult"]), marker) {
		t.Fatalf("job after isolated run: %v", job)
	}
}
