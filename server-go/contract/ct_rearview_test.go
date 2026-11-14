//go:build contract

package contract

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

var rearviewStatusShape = obj{"count": "number", "lastMilestone": "number", "nextMilestone": "number|null", "pendingMilestoneAck": "bool"}

// The ledger is process-global and only grows (no delete route), so these
// tests assert relative to what is there, never absolute counts.
func TestRearviewReadsAndValidation(t *testing.T) {
	c := newClient(t)

	// route: GET /api/rearview/status
	st := c.get("/api/rearview/status").Want(200).Obj()
	assertShape(t, "rearview status", st, rearviewStatusShape)
	count := st["count"].(float64)
	if next, ok := st["nextMilestone"].(float64); ok && next <= count {
		t.Errorf("nextMilestone %v must exceed count %v", next, count)
	}

	// route: GET /api/rearview/entries
	ents := c.get("/api/rearview/entries").Want(200).Obj()
	assertShape(t, "rearview entries", ents, obj{"entries": arr{}})

	// route: GET /api/rearview/stats
	stats := c.get("/api/rearview/stats").Want(200).Obj()
	assertShape(t, "rearview stats", stats, obj{
		"total": "number", "byMark": obj{"✓": "number", "!": "number", "?": "number"},
		"byWaypoint": obj{}, "avgChainLength": "number",
	})

	// route: GET /api/rearview/entry/:id
	r := c.get("/api/rearview/entry/" + uniq("rv_nope"))
	r.Want(404)
	if got := str(r.Obj()["error"]); got != "entry not found" {
		t.Errorf("unknown entry error = %q", got)
	}

	// route: POST /api/rearview/ack
	if ok := c.post("/api/rearview/ack", map[string]any{}).Want(200).Obj()["ok"]; ok != true {
		t.Errorf("ack ok = %v", ok)
	}
	if p := c.get("/api/rearview/status").Want(200).Obj()["pendingMilestoneAck"]; p != false {
		t.Errorf("pendingMilestoneAck after ack = %v, want false", p)
	}
}

// A chat turn appends one ledger line ("turn>…", mark, the thread id kept
// locally); entries/entry/stats/freeze all read it.
func TestRearviewTurnEntryAndFreeze(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	llm.On(mockllm.MatchUserText("rearview probe"), mockllm.Reply{Text: "ok"})
	th := ctThread(t, c, map[string]any{"model": model})
	tid := str(th["id"])

	before := c.get("/api/rearview/status").Want(200).Obj()["count"].(float64)
	totalBefore := c.get("/api/rearview/stats").Want(200).Obj()["total"].(float64)

	// route: WS /ws/threads
	ws := wsDial(t, "/ws/threads")
	mark := generate(t, ws, tid, model, "rearview probe")
	turnEvents(t, ws, mark, tid)

	// route: GET /api/rearview/entries
	var entry map[string]any
	eventually(t, 10*time.Second, "rearview entry for the turn", func() bool {
		for _, e := range c.get("/api/rearview/entries?limit=50").Want(200).Obj()["entries"].([]any) {
			if m, _ := e.(map[string]any); dig(m, "x", "threadId") == tid {
				entry = m
				return true
			}
		}
		return false
	})
	assertShape(t, "rearview entry", entry, obj{"i": "string", "t": "string", "c": "string", "m": "string", "x": obj{"threadId": "string"}})
	id := str(entry["i"])
	if !strings.HasPrefix(id, "rv_") {
		t.Errorf("entry id %q, want rv_ prefix", id)
	}
	if !strings.HasPrefix(str(entry["c"]), "turn") {
		t.Errorf("chain %q, want it to start at turn", entry["c"])
	}
	if m := str(entry["m"]); m != "✓" && m != "!" && m != "?" {
		t.Errorf("mark %q", m)
	}
	if ts := str(entry["t"]); len(ts) != 17 || !strings.HasSuffix(ts, "Z") {
		t.Errorf("time %q, want minute precision YYYY-MM-DDTHH:MMZ", ts)
	}

	// Newest first; limit trims.
	one := c.get("/api/rearview/entries?limit=1").Want(200).Obj()["entries"].([]any)
	if len(one) != 1 {
		t.Fatalf("limit=1 returned %d entries", len(one))
	}

	// route: GET /api/rearview/entry/:id
	got := c.get("/api/rearview/entry/" + esc(id)).Want(200).Obj()
	if got["i"] != id || got["c"] != entry["c"] {
		t.Errorf("entry/:id = %v, want %v", got, entry)
	}

	// route: GET /api/rearview/status
	if n := c.get("/api/rearview/status").Want(200).Obj()["count"].(float64); n < before+1 {
		t.Errorf("count %v after a turn, want >= %v", n, before+1)
	}
	// route: GET /api/rearview/stats
	stats := c.get("/api/rearview/stats").Want(200).Obj()
	if n := stats["total"].(float64); n < totalBefore+1 {
		t.Errorf("stats total %v, want >= %v", n, totalBefore+1)
	}
	if n, _ := dig(stats, "byWaypoint", "turn").(float64); n < 1 {
		t.Errorf("byWaypoint.turn = %v", dig(stats, "byWaypoint", "turn"))
	}
	byMark := stats["byMark"].(map[string]any)
	total := stats["total"].(float64)
	if byMark["✓"].(float64)+byMark["!"].(float64)+byMark["?"].(float64) != total {
		t.Errorf("byMark %v does not sum to total %v", byMark, total)
	}

	// route: POST /api/rearview/freeze
	fr := c.post("/api/rearview/freeze", map[string]any{"onlyMarks": []string{str(entry["m"])}}).Want(200).Obj()
	assertShape(t, "freeze", fr, obj{"path": "string", "lines": "number"})
	path := str(fr["path"])
	t.Cleanup(func() { os.Remove(path) })
	if !strings.Contains(path, "/rearview/snapshots/rearview-") || !strings.HasSuffix(path, ".txt") {
		t.Errorf("snapshot path %q", path)
	}
	if want := byMark[str(entry["m"])].(float64); fr["lines"].(float64) < want {
		t.Errorf("frozen lines %v < byMark %v", fr["lines"], want)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read snapshot: %v", err)
	}
	text := string(data)
	if !strings.HasPrefix(text, "# Alma 倒后镜快照 / Rearview snapshot\n") {
		t.Errorf("snapshot header: %.200q", text)
	}
	wantLine := str(entry["t"]) + " " + id + " " + str(entry["c"]) + " " + str(entry["m"])
	if !strings.Contains(text, wantLine+"\n") {
		t.Errorf("snapshot lacks %q", wantLine)
	}
	if strings.Contains(text, tid) {
		t.Errorf("snapshot leaks the thread id")
	}
	// Unknown marks are dropped; nothing left means every line.
	all := c.post("/api/rearview/freeze", map[string]any{"onlyMarks": []string{"x"}}).Want(200).Obj()
	t.Cleanup(func() { os.Remove(str(all["path"])) })
	if all["lines"].(float64) < total {
		t.Errorf("freeze with only bogus marks: %v lines, want all (>= %v)", all["lines"], total)
	}
	// Freezing acknowledges the milestone.
	if p := c.get("/api/rearview/status").Want(200).Obj()["pendingMilestoneAck"]; p != false {
		t.Errorf("pendingMilestoneAck after freeze = %v", p)
	}
}

// Number(req.query.limit) || 100: junk, 0 and an empty limit read like no
// limit; a negative one is slice(n) from the front. entry/:id answers the
// same bytes as the entries list holds for that id.
func TestRearviewLimitQuirks(t *testing.T) {
	c := newClient(t)
	all := string(c.get("/api/rearview/entries").Want(200).Body)
	for _, q := range []string{"?limit=", "?limit=0", "?limit=abc", "?other=1"} {
		if got := string(c.get("/api/rearview/entries" + q).Want(200).Body); got != all {
			t.Errorf("entries%s = %s, want %s", q, got, all)
		}
	}
	if got := string(c.get("/api/rearview/entries?limit=-100000").Want(200).Body); got != `{"entries":[]}` {
		t.Errorf("limit=-100000 = %s", got)
	}
	ents := c.get("/api/rearview/entries?limit=%201%20").Want(200).Obj()["entries"].([]any)
	if len(ents) > 1 {
		t.Fatalf("limit=' 1 ' returned %d", len(ents))
	}
	if len(ents) == 1 {
		id := str(ents[0].(map[string]any)["i"])
		raw := c.get("/api/rearview/entries?limit=1").Want(200).Body
		one := c.get("/api/rearview/entry/" + esc(id)).Want(200).Body
		if want := `{"entries":[` + string(one) + `]}`; string(raw) != want {
			t.Errorf("entry/:id bytes %s, entries %s", one, raw)
		}
	}
}
