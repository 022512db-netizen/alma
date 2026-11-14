//go:build contract

package contract

import (
	"fmt"
	"net/url"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

var mcUsageBucket = obj{
	"inputTokens": "number", "outputTokens": "number", "cachedTokens": "number", "cacheWriteTokens": "number",
	"reasoningTokens": "number", "totalTokens": "number", "cost": "number", "messageCount": "number",
}

func mcWith(base obj, extra obj) obj {
	o := obj{}
	for k, v := range base {
		o[k] = v
	}
	for k, v := range extra {
		o[k] = v
	}
	return o
}

var mcUsageStatsShape = obj{
	"summary": obj{
		"totalInputTokens": "number", "totalOutputTokens": "number", "totalCachedTokens": "number",
		"totalCacheWriteTokens": "number", "totalReasoningTokens": "number", "totalTokens": "number",
		"totalCost": "number", "messageCount": "number", "includedModelCount": "number", "unknownPricingModelCount": "number",
	},
	"byProvider":   arr{mcWith(mcUsageBucket, obj{"providerId": "string", "providerName": "string", "providerType": "string", "pricingStatus": "string"})},
	"byModel":      arr{mcWith(mcUsageBucket, obj{"modelId": "string", "providerId": "string", "providerName": "string", "pricingStatus": "string"})},
	"byDate":       arr{mcWith(mcUsageBucket, obj{"date": "string"})},
	"activityData": arr{obj{"date": "string", "count": "number", "level": "number"}},
	"pricingReady": "bool",
}

var mcUsageNonce atomic.Int64

// mcUsageStats reads /api/usage/stats past its 60s response cache: the cache
// key includes endDate, so every call varies its far-future endDate.
func mcUsageStats(t *testing.T, c *ctClient, q url.Values) map[string]any {
	t.Helper()
	if q.Get("endDate") == "" {
		q.Set("endDate", fmt.Sprintf("2099-01-01T00:00:00.%03dZ", mcUsageNonce.Add(1)%1000))
	}
	return c.get("/api/usage/stats?" + q.Encode()).Want(200).Obj()
}

func TestUsageStats(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	prov, model := ctProvider(t, c, llm, "custom")
	pid := str(prov["id"])
	th := ctThread(t, c, map[string]any{"model": model})
	tid := str(th["id"])
	llm.On(mockllm.MatchUserText("ct-usage-turn"), mockllm.Reply{Text: "counted", Usage: &mockllm.Usage{Input: 40, Output: 6}})
	ws := wsDial(t, "/ws/threads")
	turnEvents(t, ws, generate(t, ws, tid, model, "ct-usage-turn"), tid)

	// route: GET /api/usage/stats
	var st map[string]any
	eventually(t, 15*time.Second, "usage of the turn in /api/usage/stats", func() bool {
		st = mcUsageStats(t, c, url.Values{"providerId": {pid}})
		n, _ := dig(st, "summary", "messageCount").(float64)
		return n >= 1
	})
	assertShape(t, "usage stats", st, mcUsageStatsShape)
	if in, _ := dig(st, "summary", "totalInputTokens").(float64); in < 40 {
		t.Fatalf("totalInputTokens %v < 40", in)
	}
	if out, _ := dig(st, "summary", "totalOutputTokens").(float64); out < 6 {
		t.Fatalf("totalOutputTokens %v < 6", out)
	}
	var row map[string]any
	for _, p := range st["byProvider"].([]any) {
		if dig(p, "providerId") == pid {
			row = p.(map[string]any)
		}
	}
	if row == nil || row["providerName"] != "CT custom" || row["providerType"] != "custom" {
		t.Fatalf("byProvider row for %s: %v", pid, st["byProvider"])
	}
	found := false
	for _, m := range st["byModel"].([]any) {
		if dig(m, "providerId") == pid && dig(m, "modelId") == "mock-custom" {
			found = true
		}
	}
	if !found || len(st["byDate"].([]any)) < 1 {
		t.Fatalf("byModel %v byDate %v", st["byModel"], st["byDate"])
	}
	if n := len(st["activityData"].([]any)); n < 365 || n > 367 {
		t.Fatalf("activityData covers %d days, want a year", n)
	}

	// The model filter and each period keep the turn; a window in the past
	// and an unknown provider drop it.
	for _, q := range []url.Values{
		{"providerId": {pid}, "modelId": {"mock-custom"}},
		{"providerId": {pid}, "period": {"day"}},
		{"providerId": {pid}, "period": {"week"}},
		{"providerId": {pid}, "period": {"month"}},
		{"providerId": {pid}, "period": {"year"}},
		{"providerId": {pid}, "period": {"all"}},
	} {
		s := mcUsageStats(t, c, q)
		assertShape(t, "usage stats "+q.Encode(), s, mcUsageStatsShape)
		if n, _ := dig(s, "summary", "messageCount").(float64); n < 1 {
			t.Fatalf("%s: messageCount %v", q.Encode(), n)
		}
	}
	for _, q := range []url.Values{
		{"providerId": {mcToken("noprov")}},
		{"providerId": {pid}, "modelId": {"other-model"}},
		{"providerId": {pid}, "startDate": {"2000-01-01T00:00:00.000Z"}, "endDate": {"2000-01-02T00:00:00.000Z"}},
	} {
		s := mcUsageStats(t, c, q)
		assertShape(t, "empty usage stats", s, obj{"summary": obj{"messageCount": float64(0), "totalTokens": float64(0)}, "byProvider": arr{}, "byModel": arr{}, "byDate": arr{}})
		if len(s["byProvider"].([]any)) != 0 || len(s["byDate"].([]any)) != 0 {
			t.Fatalf("%s: rows %v", q.Encode(), s)
		}
	}
}

func TestUsageMigration(t *testing.T) {
	c := newClient(t)
	// route: GET /api/usage/migration-status
	st := c.get("/api/usage/migration-status").Want(200).Obj()
	assertShape(t, "migration status", st, obj{
		"status": "string", "progress": "number", "total": "number", "percentage": "number",
		"startedAt?": "string|null", "completedAt?": "string|null", "error?": "string|null",
	})
	// route: POST /api/usage/start-migration
	r := c.post("/api/usage/start-migration", nil).Want(200).Obj()
	assertShape(t, "start migration", r, obj{"success": true, "message": "string"})
	if m := r["message"]; m != "Migration started" && m != "Migration already running" {
		t.Fatalf("start-migration message %v", m)
	}
	// Starting it again after completion is a no-op that still answers 200;
	// the status then stays a final one.
	eventually(t, 20*time.Second, "migration finished", func() bool {
		s := str(c.get("/api/usage/migration-status").Want(200).Obj()["status"])
		return s == "completed" || s == "failed"
	})
	c.post("/api/usage/start-migration", nil).Want(200)
	if s := c.get("/api/usage/migration-status").Want(200).Obj(); s["status"] != "completed" && s["status"] != "failed" {
		t.Fatalf("status after a second start: %v", s)
	}
}
