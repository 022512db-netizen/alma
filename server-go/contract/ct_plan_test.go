//go:build contract

package contract

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var pbPlanSnapshotShape = obj{
	"exists": "bool", "workspacePath": "string", "tasks": "array", "current": "object|null",
	"openFeedback": "object|null", "progress": obj{"done": "number", "total": "number"},
}

var pbPlanBlockShape = obj{
	"ref": "string", "id": "string", "type": "string", "title": "string", "status": "string",
	"runs": "number", "cycles": "number",
}

// pbPlanManifest is a two-task plan: T1 = implementation B1 + review R1
// (after B1); T2 (after T1) = implementation B1.
func pbPlanManifest(title string) map[string]any {
	return map[string]any{
		"title": title, "goal": "ct goal",
		"tasks": []any{
			map[string]any{"id": "T1", "title": "first", "acceptance": []string{"works"}, "blocks": []any{
				map[string]any{"id": "B1", "type": "implementation", "title": "build", "instructions": "do it"},
				map[string]any{"id": "R1", "type": "review", "title": "check", "instructions": "review it", "deps": []string{"B1"}, "maxReviewCycles": 3},
			}},
			map[string]any{"id": "T2", "title": "second", "deps": []string{"T1"}, "blocks": []any{
				map[string]any{"id": "B1", "type": "implementation", "title": "more", "instructions": "do more"},
			}},
		},
	}
}

// pbBlockStatus returns the status of block ref in a plan snapshot.
func pbBlockStatus(snap map[string]any, ref string) string {
	tasks, _ := snap["tasks"].([]any)
	for _, t := range tasks {
		bs, _ := dig(t, "blocks").([]any)
		for _, b := range bs {
			if dig(b, "ref") == ref {
				return str(dig(b, "status"))
			}
		}
	}
	return ""
}

func pbPlanDir(t *testing.T) string {
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestPlanResolveErrorsAndEmpty(t *testing.T) {
	c := newClient(t)
	dir := pbPlanDir(t)
	// route: GET /api/plan
	v := c.get("/api/plan").Want(400).Obj()
	assertShape(t, "no dir", v, obj{"error": "string"})
	c.get("/api/plan?dir=" + url.QueryEscape(filepath.Join(dir, "ct-missing", "deeper"))).Want(400)
	c.get("/api/plan?threadId=ct-no-such-thread").Want(400)

	snap := c.get("/api/plan?dir=" + url.QueryEscape(dir)).Want(200).Obj()
	assertShape(t, "empty plan", snap, pbPlanSnapshotShape)
	if snap["exists"] != false || snap["workspacePath"] != dir || len(snap["tasks"].([]any)) != 0 || dig(snap, "progress", "total") != 0.0 {
		t.Fatalf("empty plan snapshot: %v", snap)
	}

	// No plan yet: mutations that need one are 404; delete and archive are no-ops.
	// route: POST /api/plan/claim
	c.post("/api/plan/claim", map[string]any{"dir": dir}).Want(404)
	// route: POST /api/plan/reset
	c.post("/api/plan/reset", map[string]any{"dir": dir}).Want(404)
	// route: GET /api/plan/block
	c.get("/api/plan/block?ref=T1:B1&dir=" + url.QueryEscape(dir)).Want(404)
	// route: POST /api/plan/submit
	c.post("/api/plan/submit", map[string]any{"dir": dir, "ref": "T1:B1", "report": "x"}).Want(404)
	// route: POST /api/plan/review
	c.post("/api/plan/review", map[string]any{"dir": dir, "ref": "T1:R1", "verdict": "passed"}).Want(404)
	// route: POST /api/plan/resolve
	c.post("/api/plan/resolve", map[string]any{"dir": dir, "report": "x"}).Want(404)
	// route: POST /api/plan/blocked
	c.post("/api/plan/blocked", map[string]any{"dir": dir, "ref": "T1:B1", "reason": "x"}).Want(404)
	// route: POST /api/plan/archive
	a := c.post("/api/plan/archive", map[string]any{"dir": dir}).Want(200).Obj()
	assertShape(t, "archive nothing", a, obj{"archivedTo": "null"})
	// route: DELETE /api/plan
	d := c.delBody("/api/plan", map[string]any{"dir": dir}).Want(200).Obj()
	assertShape(t, "delete nothing", d, obj{"deleted": true})

	// Validation: every problem is listed in one 400.
	// route: POST /api/plan
	bad := c.post("/api/plan", map[string]any{"dir": dir, "plan": map[string]any{"title": "x", "tasks": []any{
		map[string]any{"id": "bad id", "title": "t", "blocks": []any{}},
	}}}).Want(400).Obj()
	if e := str(bad["error"]); !strings.HasPrefix(e, "Invalid plan:") || !strings.Contains(e, "plan.goal is required") || !strings.Contains(e, `task id "bad id" is invalid`) {
		t.Fatalf("invalid plan error: %q", e)
	}
	cyc := c.post("/api/plan", map[string]any{"dir": dir, "plan": map[string]any{"title": "x", "goal": "g", "tasks": []any{
		map[string]any{"id": "T1", "title": "t", "blocks": []any{
			map[string]any{"id": "R1", "type": "review", "title": "r", "instructions": "i"},
		}},
	}}}).Want(400).Obj()
	if e := str(cyc["error"]); !strings.Contains(e, "needs at least one implementation block") {
		t.Fatalf("review-only task error: %q", e)
	}
	c.post("/api/plan", map[string]any{"dir": dir}).Want(400)
	if _, err := os.Stat(filepath.Join(dir, ".alma", "plan", "plan.json")); err == nil {
		t.Fatalf("a rejected plan was written")
	}
}

func TestPlanLifecycle(t *testing.T) {
	c := newClient(t)
	ws := wsDial(t, "/ws/threads")
	dir := pbPlanDir(t)
	owner := uniq("ct-plan-owner")
	q := "?dir=" + url.QueryEscape(dir)

	// route: POST /api/plan
	// route: WS /ws/threads
	mark := ws.mark()
	from := b25LogLen(t)
	snap := c.post("/api/plan", map[string]any{"dir": dir, "threadId": owner, "plan": pbPlanManifest("CT Plan")}).Want(200).Obj()
	assertShape(t, "set plan", snap, pbPlanSnapshotShape)
	assertShape(t, "set plan", snap, obj{
		"exists": true, "workspacePath": dir, "ownerThreadId": owner, "title": "CT Plan", "goal": "ct goal",
		"createdAt": "string", "updatedAt": "string", "progress": obj{"done": 0.0, "total": 3.0},
		"tasks": arr{obj{"id": "string", "title": "string", "status": "string", "deps": "array", "blocks": arr{pbPlanBlockShape}}},
	})
	if pbBlockStatus(snap, "T1:B1") != "ready" || pbBlockStatus(snap, "T1:R1") != "pending" || pbBlockStatus(snap, "T2:B1") != "pending" {
		t.Fatalf("initial statuses: %v", snap["tasks"])
	}
	if dig(snap, "tasks", 0, "blocks", 1, "maxReviewCycles") != 3.0 || dig(snap, "tasks", 1, "deps", 0) != "T1" {
		t.Fatalf("snapshot details: %v", snap["tasks"])
	}
	ev := ws.waitFor(mark, 5*time.Second, "plan_update", func(m map[string]any) bool {
		return m["type"] == "plan_update" && dig(m, "data", "workspacePath") == dir
	})
	assertShape(t, "plan_update", ev, obj{"type": "plan_update", "timestamp": "string", "data": obj{"threadId": owner, "workspacePath": dir, "snapshot": pbPlanSnapshotShape}})
	if dig(ev, "data", "snapshot", "exists") != true {
		t.Fatalf("plan_update snapshot: %v", ev)
	}
	// Lifecycle endgame F6: the broadcast came as a pushed refs effect.
	lifecycleF6Check(t, from, "plan_update")
	if _, err := os.Stat(filepath.Join(dir, ".alma", "plan", "plan.json")); err != nil {
		t.Fatalf("plan.json not written: %v", err)
	}

	// A sub-directory resolves to the plan root (walks up like git).
	sub := filepath.Join(dir, "src", "pkg")
	os.MkdirAll(sub, 0o755)
	// route: GET /api/plan
	if got := c.get("/api/plan?dir=" + url.QueryEscape(sub)).Want(200).Obj(); got["workspacePath"] != dir || got["exists"] != true {
		t.Fatalf("sub-dir lookup: %v", got)
	}
	// Thread-scoped reads: only the owner sees it.
	if got := c.get("/api/plan" + q + "&threadId=" + esc(owner)).Want(200).Obj(); got["exists"] != true {
		t.Fatalf("owner read: %v", got)
	}
	if got := c.get("/api/plan" + q + "&threadId=ct-other-thread").Want(200).Obj(); got["exists"] != false || len(got["tasks"].([]any)) != 0 {
		t.Fatalf("other thread sees the plan: %v", got)
	}
	// Another thread may not mutate it.
	// route: POST /api/plan/claim
	c.post("/api/plan/claim", map[string]any{"dir": dir, "threadId": "ct-other-thread"}).Want(409)

	// route: GET /api/plan/block
	blk := c.get("/api/plan/block" + q + "&ref=T1:B1").Want(200).Obj()
	assertShape(t, "block detail", blk, obj{
		"ref": "T1:B1", "type": "implementation", "title": "build", "instructions": "do it", "status": "ready",
		"runs": 0.0, "cycles": 0.0, "deps": arr{}, "task": obj{"id": "T1", "title": "first", "acceptance": arr{"string"}}, "artifacts": arr{},
	})
	c.get("/api/plan/block" + q + "&ref=nocolon").Want(400)
	c.get("/api/plan/block" + q + "&ref=T9:B1").Want(404)
	c.get("/api/plan/block" + q + "&ref=T1:B9").Want(404)

	body := func(extra map[string]any) map[string]any {
		m := map[string]any{"dir": dir, "threadId": owner}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}

	// Claim the first ready block; claiming again returns the same one.
	cl := c.post("/api/plan/claim", body(nil)).Want(200).Obj()
	assertShape(t, "claim", cl, obj{"kind": "block", "ref": "T1:B1", "blockType": "implementation", "packet": "string", "alreadyClaimed": false})
	if !strings.Contains(str(cl["packet"]), "# Work packet — T1:B1: build") {
		t.Fatalf("packet: %q", cl["packet"])
	}
	cl = c.post("/api/plan/claim", body(nil)).Want(200).Obj()
	assertShape(t, "re-claim", cl, obj{"kind": "block", "ref": "T1:B1", "alreadyClaimed": true})
	cur := c.get("/api/plan" + q).Want(200).Obj()
	assertShape(t, "current", cur, obj{"current": obj{"kind": "block", "id": "T1:B1", "claimedAt": "string"}})

	// route: POST /api/plan/submit
	c.post("/api/plan/submit", body(map[string]any{"ref": "T1:B1", "report": "  "})).Want(400)
	c.post("/api/plan/submit", body(map[string]any{"ref": "T1:R1", "report": "r"})).Want(400)
	c.post("/api/plan/submit", body(map[string]any{"ref": "T2:B1", "report": "r"})).Want(400) // another item is in progress
	mark = ws.mark()
	sub1 := c.post("/api/plan/submit", body(map[string]any{"ref": "T1:B1", "report": "ct report body"})).Want(200).Obj()
	assertShape(t, "submit", sub1, obj{"ref": "T1:B1", "runId": 1.0, "status": "done", "reportPath": "string", "next": "string"})
	if b, err := os.ReadFile(str(sub1["reportPath"])); err != nil || !strings.Contains(string(b), "ct report body") {
		t.Fatalf("report file: %v %q", err, b)
	}
	ws.waitFor(mark, 5*time.Second, "plan_update after submit", func(m map[string]any) bool {
		return m["type"] == "plan_update" && dig(m, "data", "workspacePath") == dir && pbBlockStatus(dig(m, "data", "snapshot").(map[string]any), "T1:B1") == "done"
	})
	if got := c.get("/api/plan/block" + q + "&ref=T1:B1").Want(200).Obj(); got["runs"] != 1.0 || len(got["artifacts"].([]any)) != 1 {
		t.Fatalf("block after submit: %v", got)
	}

	// Review: needs_changes opens feedback, which outranks everything.
	cl = c.post("/api/plan/claim", body(nil)).Want(200).Obj()
	assertShape(t, "claim review", cl, obj{"kind": "block", "ref": "T1:R1", "blockType": "review", "alreadyClaimed": false})
	if !strings.Contains(str(cl["packet"]), "ct report body") {
		t.Fatalf("review packet lacks the implementation report: %q", cl["packet"])
	}
	// route: POST /api/plan/review
	c.post("/api/plan/review", body(map[string]any{"ref": "T1:R1", "verdict": "maybe"})).Want(400)
	c.post("/api/plan/review", body(map[string]any{"ref": "T1:R1", "verdict": "needs_changes"})).Want(400)
	c.post("/api/plan/review", body(map[string]any{"ref": "T1:B1", "verdict": "passed"})).Want(400)
	rv := c.post("/api/plan/review", body(map[string]any{"ref": "T1:R1", "verdict": "needs_changes", "notes": "fix the edge case"})).Want(200).Obj()
	assertShape(t, "needs_changes", rv, obj{"ref": "T1:R1", "verdict": "needs_changes", "cycles": 1.0, "status": "ready", "feedbackId": "FB-1", "resultPath": "string", "next": "string"})
	fbSnap := c.get("/api/plan" + q).Want(200).Obj()
	assertShape(t, "open feedback", fbSnap, obj{"current": "null", "openFeedback": obj{"id": "FB-1", "sourceRef": "T1:R1", "content": "fix the edge case", "status": "open", "createdAt": "string"}})
	cl = c.post("/api/plan/claim", body(nil)).Want(200).Obj()
	assertShape(t, "claim feedback", cl, obj{"kind": "feedback", "feedbackId": "FB-1", "packet": "string", "alreadyClaimed": false})

	// route: POST /api/plan/resolve
	c.post("/api/plan/resolve", body(map[string]any{"report": ""})).Want(400)
	rs := c.post("/api/plan/resolve", body(map[string]any{"report": "fixed it"})).Want(200).Obj()
	assertShape(t, "resolve", rs, obj{"feedbackId": "FB-1", "reviewRef": "T1:R1", "reportPath": "string", "next": "string"})
	c.post("/api/plan/resolve", body(map[string]any{"report": "again"})).Want(404)

	cl = c.post("/api/plan/claim", body(nil)).Want(200).Obj()
	assertShape(t, "claim re-review", cl, obj{"kind": "block", "ref": "T1:R1"})
	rv = c.post("/api/plan/review", body(map[string]any{"ref": "T1:R1", "verdict": "passed", "notes": "good"})).Want(200).Obj()
	assertShape(t, "passed", rv, obj{"ref": "T1:R1", "verdict": "passed", "cycles": 1.0, "status": "done", "outcome": "passed"})

	// T1 done unlocks T2.
	snap = c.get("/api/plan" + q).Want(200).Obj()
	if pbBlockStatus(snap, "T2:B1") != "ready" || dig(snap, "tasks", 0, "status") != "done" || dig(snap, "progress", "done") != 2.0 {
		t.Fatalf("after T1: %v", snap)
	}

	// route: POST /api/plan/blocked
	c.post("/api/plan/blocked", body(map[string]any{"ref": "T2:B1"})).Want(400)                   // reason required
	c.post("/api/plan/blocked", body(map[string]any{"ref": "T1:B1", "reason": "x"})).Want(400)    // already done
	c.post("/api/plan/blocked", body(map[string]any{"ref": "T2:B1", "blocked": false})).Want(400) // not blocked
	c.post("/api/plan/blocked", body(map[string]any{"ref": "T2:B9", "reason": "x"})).Want(404)
	bs := c.post("/api/plan/blocked", body(map[string]any{"ref": "T2:B1", "reason": "waiting on ct"})).Want(200).Obj()
	assertShape(t, "blocked", bs, pbPlanSnapshotShape)
	if pbBlockStatus(bs, "T2:B1") != "blocked" || dig(bs, "tasks", 1, "blocks", 0, "blockedReason") != "waiting on ct" {
		t.Fatalf("blocked snapshot: %v", bs["tasks"])
	}
	none := c.post("/api/plan/claim", body(nil)).Want(200).Obj()
	if none["kind"] != "none" || !strings.Contains(str(none["reason"]), "T2:B1 (waiting on ct)") {
		t.Fatalf("claim with only blocked work: %v", none)
	}
	bs = c.post("/api/plan/blocked", body(map[string]any{"ref": "T2:B1", "blocked": false})).Want(200).Obj()
	if pbBlockStatus(bs, "T2:B1") != "ready" {
		t.Fatalf("unblocked: %v", bs["tasks"])
	}

	// An unfinished, started plan cannot be replaced without force.
	c.post("/api/plan", body(map[string]any{"plan": pbPlanManifest("CT Plan 2")})).Want(409)

	// Finish it: claim + submit T2:B1, then claim says complete.
	c.post("/api/plan/claim", body(nil)).Want(200)
	c.post("/api/plan/submit", body(map[string]any{"ref": "T2:B1", "report": "done"})).Want(200)
	done := c.post("/api/plan/claim", body(nil)).Want(200).Obj()
	if done["kind"] != "none" || !strings.Contains(str(done["reason"]), "plan is complete") {
		t.Fatalf("claim on a finished plan: %v", done)
	}

	// route: POST /api/plan/reset
	rst := c.post("/api/plan/reset", body(nil)).Want(200).Obj()
	if dig(rst, "progress", "done") != 0.0 || pbBlockStatus(rst, "T1:B1") != "ready" || rst["openFeedback"] != nil {
		t.Fatalf("reset: %v", rst)
	}
	if _, err := os.Stat(filepath.Join(dir, ".alma", "plan", "results")); !os.IsNotExist(err) {
		t.Fatalf("reset kept results: %v", err)
	}

	// force replaces a started plan, archiving the previous one.
	c.post("/api/plan/claim", body(nil)).Want(200)
	rep := c.post("/api/plan", body(map[string]any{"plan": pbPlanManifest("CT Plan 2"), "force": true})).Want(200).Obj()
	if rep["title"] != "CT Plan 2" || rep["current"] != nil {
		t.Fatalf("forced replace: %v", rep)
	}
	arch, _ := os.ReadDir(filepath.Join(dir, ".alma", "plan-archive"))
	if len(arch) != 1 || !strings.HasSuffix(arch[0].Name(), "-ct-plan") {
		t.Fatalf("archive after force: %v", arch)
	}

	// route: POST /api/plan/archive
	ar := c.post("/api/plan/archive", body(nil)).Want(200).Obj()
	if p := str(ar["archivedTo"]); !strings.HasPrefix(p, filepath.Join(dir, ".alma", "plan-archive")+string(filepath.Separator)) || !strings.HasSuffix(p, "-ct-plan-2") {
		t.Fatalf("archive: %v", ar)
	}
	if got := c.get("/api/plan" + q).Want(200).Obj(); got["exists"] != false {
		t.Fatalf("plan still exists after archive: %v", got)
	}

	// route: DELETE /api/plan
	c.post("/api/plan", body(map[string]any{"plan": pbPlanManifest("CT Plan 3")})).Want(200)
	mark = ws.mark()
	del := c.delBody("/api/plan", body(nil)).Want(200).Obj()
	assertShape(t, "delete", del, obj{"deleted": true})
	ws.waitFor(mark, 5*time.Second, "plan_update after delete", func(m map[string]any) bool {
		return m["type"] == "plan_update" && dig(m, "data", "workspacePath") == dir && dig(m, "data", "snapshot", "exists") == false
	})
	if got := c.get("/api/plan" + q).Want(200).Obj(); got["exists"] != false {
		t.Fatalf("plan exists after delete: %v", got)
	}
	// DELETE also reads params from the query string.
	c.post("/api/plan", body(map[string]any{"plan": pbPlanManifest("CT Plan 4")})).Want(200)
	c.del("/api/plan" + q + "&threadId=" + esc(owner)).Want(200)
	if got := c.get("/api/plan" + q).Want(200).Obj(); got["exists"] != false {
		t.Fatalf("plan exists after DELETE ?dir=: %v", got)
	}
}
