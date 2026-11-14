//go:build contract

package contract

import (
	"encoding/json"
	"fmt"
	"net/url"
	"testing"
	"time"
)

// TestCtUsageStatsB53 reads GET /api/usage/stats over seeded usage_records
// and aux_usage_records (B53): the date window, provider and model filters,
// the aux rows merged into the same model and date, stored and overridden
// prices (a priced model, a plan-included one, one without a price), a
// provider that is not in the table, a bare model id, and the activity
// heatmap's peak day. Node, Go, go-proxy and TURNS share one golden.
func TestCtUsageStatsB53(t *testing.T) {
	c := newClient(t)
	db := ctDB(t)
	llm := ctLLM(t)
	n := newB22Norm()
	prov, _ := ctProvider(t, c, llm, "custom")
	pid := str(prov["id"])
	n.add(pid, "<pid>")
	var lines []string
	t.Cleanup(func() {
		ctExec(t, db, `DELETE FROM usage_records WHERE id LIKE 'ct-b53-%'`)
		ctExec(t, db, `DELETE FROM aux_usage_records WHERE id LIKE 'ct-b53-%'`)
		ctExec(t, db, `DELETE FROM chat_messages WHERE id = 'ct-b53-msg'`)
		ctExec(t, db, `DELETE FROM chat_threads WHERE id = 'ct-b53-thread'`)
	})
	ctExec(t, db, `INSERT INTO chat_threads (id, title, metadata, created_at, updated_at) VALUES ('ct-b53-thread', 'B53', '{"activePath":[],"_activePathRebuilt":true}', '2001-01-01T00:00:00.000Z', '2001-01-01T00:00:00.000Z')`)
	ctExec(t, db, `INSERT INTO chat_messages (id, thread_id, depth, message, timestamp, created_at, updated_at) VALUES ('ct-b53-msg', 'ct-b53-thread', 0, '{"id":"ct-b53-msg","role":"user","parts":[]}', '2001-01-01T00:00:00.000Z', '2001-01-01T00:00:00.000Z', '2001-01-01T00:00:00.000Z')`)

	// The stats come from usage_records only once the migration finished.
	eventually(t, 30*time.Second, "usage migration completed", func() bool {
		s := str(c.get("/api/usage/migration-status").Want(200).Obj()["status"])
		if s == "pending" || s == "failed" {
			c.post("/api/usage/start-migration", nil).Want(200)
		}
		return s == "completed"
	})

	ctExec(t, db, `UPDATE providers SET available_models = ? WHERE id = ?`,
		`[{"id":"ct-b53-priced","name":"P","capabilities":{"pricing":{"input":2,"output":8,"cacheRead":0.5,"cacheWrite":1.25}}},`+
			`{"id":"ct-b53-plan","name":"Plan","capabilities":{"pricing":{"input":3,"output":3}},"capabilityOverrides":{"pricing":{"input":0,"output":0}}},`+
			`{"id":"ct-b53-none","name":"None"}]`, pid)

	recent := time.Now().AddDate(0, 0, -200).UTC().Format("2006-01-02")
	n.sub(recent, "<recent>")
	rec := func(table, id, model, provider, date, ts string, in, out, cached, write, reason, total int) {
		t.Helper()
		var m, p any
		if model != "" {
			m = model
		}
		if provider != "" {
			p = provider
		}
		cols, vals := "message_id, thread_id", "'ct-b53-msg', 'ct-b53-thread'"
		if table == "aux_usage_records" {
			cols, vals = "purpose", "'tool-model'"
		}
		ctExec(t, db, `INSERT INTO `+table+` (id, `+cols+`, model, provider_id, date, input_tokens, output_tokens, cached_input_tokens, cache_write_input_tokens, reasoning_tokens, total_tokens, timestamp, created_at)
			VALUES (?, `+vals+`, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '2001-01-01T00:00:00.000Z')`, id, m, p, date, in, out, cached, write, reason, total, ts)
	}
	main, aux := "usage_records", "aux_usage_records"
	rec(main, "ct-b53-1", pid+":ct-b53-priced", pid, "2001-03-01", "2001-03-01T10:00:00.000Z", 1234567, 89012, 345678, 9012, 77, 1678269)
	rec(main, "ct-b53-2", pid+":ct-b53-priced", pid, "2001-03-01", "2001-03-01T11:00:00.000Z", 1000, 2000, 0, 0, 0, 3000)
	rec(main, "ct-b53-3", pid+":ct-b53-plan", pid, "2001-03-02", "2001-03-02T10:00:00.000Z", 50000, 7000, 0, 0, 0, 57000)
	rec(main, "ct-b53-4", pid+":ct-b53-none", pid, "2001-03-03", "2001-03-03T10:00:00.000Z", 333, 444, 0, 0, 0, 777)
	rec(main, "ct-b53-5", "ct-b53-bare", "", "2001-03-03", "2001-03-03T12:00:00.000Z", 11, 22, 0, 0, 0, 33)
	rec(main, "ct-b53-6", "ct-b53-gone:ct-b53-x", "ct-b53-gone", "2001-03-04", "2001-03-04T10:00:00.000Z", 5, 6, 0, 0, 0, 11)
	rec(main, "ct-b53-7", "", "", "2001-03-04", "2001-03-04T11:00:00.000Z", 1, 1, 0, 0, 0, 2)
	rec(main, "ct-b53-8", pid+":ct-b53-priced", pid, recent, "2001-06-01T10:00:00.000Z", 9e12, 1e12, 0, 0, 0, 1e13)
	rec(aux, "ct-b53-a1", pid+":ct-b53-priced", pid, "2001-03-01", "2001-03-01T12:00:00.000Z", 4321, 123, 100, 50, 3, 4497)
	rec(aux, "ct-b53-a2", pid+":ct-b53-plan", pid, "2001-02-28", "2001-02-28T12:00:00.000Z", 8, 9, 0, 0, 0, 17)

	window := url.Values{"startDate": {"2001-01-01T00:00:00.000Z"}}
	nonce := 0
	stats := func(q url.Values) map[string]any {
		t.Helper()
		nonce++ // a fresh key past Node's 60s answer cache
		v := url.Values{}
		for k, vs := range q {
			v[k] = vs
		}
		if v.Get("endDate") == "" {
			v.Set("endDate", fmt.Sprintf("2001-12-31T00:00:00.%03dZ", nonce%1000))
		}
		return c.get("/api/usage/stats?" + v.Encode()).Want(200).Obj()
	}
	// The first answers may come before the price list is loaded.
	eventually(t, 30*time.Second, "pricingReady", func() bool { return stats(window)["pricingReady"] == true })

	step := func(name string, q url.Values) map[string]any {
		t.Helper()
		s := stats(q)
		act := s["activityData"].([]any)
		if len(act) < 365 || len(act) > 367 {
			t.Fatalf("%s: activityData covers %d days", name, len(act))
		}
		delete(s, "activityData")
		b, _ := json.Marshal(s)
		lines = append(lines, name+" "+n.str(string(b)))
		for _, e := range act {
			if dig(e, "date") == recent {
				lines = append(lines, name+" peak "+n.str(jsonStr(e)))
			}
		}
		return s
	}
	// route: GET /api/usage/stats
	step("window", window)
	step("provider", url.Values{"startDate": window["startDate"], "providerId": {pid}})
	step("model", url.Values{"startDate": window["startDate"], "modelId": {"ct-b53-priced"}})
	step("bare model", url.Values{"startDate": window["startDate"], "modelId": {"ct-b53-bare"}})
	step("march 2-3", url.Values{"startDate": {"2001-03-02T00:00:00.000Z"}, "endDate": {"2001-03-03T11:00:00.000Z"}})
	step("unknown provider", url.Values{"startDate": window["startDate"], "providerId": {"ct-b53-nobody"}})

	if ctServer() == "go" && b24HasLog(t) {
		needle := "[usage-b53] stats in Go"
		eventually(t, 10*time.Second, needle, func() bool { return b27Count(t, 0, needle) >= 1 })
	}
	goldenCompare(t, "usage_b53.golden", lines)
}
