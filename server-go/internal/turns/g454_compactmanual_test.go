package turns

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// g454Input is c9Input's eight messages as compactThread's input: rows
// named as the database names them, the last assistant row with usage.
func g454Input(t *testing.T) ManualCompactInput {
	t.Helper()
	var in struct {
		Messages []json.RawMessage `json:"messages"`
	}
	if err := json.Unmarshal(c9Input("s7"), &in); err != nil {
		t.Fatal(err)
	}
	var msgs, rows []any
	for i, raw := range in.Messages {
		v, err := jsonx.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		msgs = append(msgs, v)
		m, _ := jsonx.AsObject(v)
		row := jsonx.NewObject()
		row.Set("id", "t1--"+m.Val("id").(string))
		row.Set("role", m.Val("role"))
		if i == 5 { // a2: the last assistant row with usage
			meta, _ := jsonx.Parse([]byte(`{"usage":{"inputTokens":5000,"outputTokens":120}}`))
			row.Set("metadata", meta)
		}
		rows = append(rows, row)
	}
	return ManualCompactInput{
		Messages: msgs, Rows: rows, Window: 2000, Fixed: 100, Ratio: 1.5, KeepConfigured: 1,
		Summary: TurnStartSummaryModel{ProviderID: "p", ModelID: "m", Node: "s7"},
	}
}

// G454: compactThread past its checks: the compaction, the wire-scaled
// counts with the usage-anchored "before", the persisted marks and
// indicator, the broadcasts and the answer; nothing folded, a failed
// write, and the switches.
func TestG454ManualCompact(t *testing.T) {
	t.Setenv("ALMA_NODE_COMPACT_MANUAL", "")
	t.Setenv("ALMA_NODE_COMPACT", "")
	t.Setenv("ALMA_NODE_COMPACT_CALLBACK", "")
	th := &recThreads{}
	var bodies []string
	var persisted []string
	var persistErr error
	db := new(sql.DB)
	r := &Runner{
		Threads: th,
		DB:      func() *sql.DB { return db },
		NodeSummary: func(context.Context, string, string, string, string, string) (string, error) {
			return "## Summary\nthe gist", nil
		},
		PersistCompaction: func(_ context.Context, _ *sql.DB, body []byte) ([]string, error) {
			bodies = append(bodies, string(body))
			return []string{"clue"}, persistErr
		},
		PresendPersisted: func(_ context.Context, threadID, indicatorID string, compacted, clues []string) {
			persisted = append(persisted, threadID+"|"+strings.Join(compacted, ",")+"|"+strings.Join(clues, ","))
		},
	}
	plan, why := r.PlanManualCompact("t1", g454Input(t))
	if plan == nil {
		t.Fatalf("not planned: %s", why)
	}
	status, out := plan.Run(context.Background())
	if status != 200 || out.Val("success") != true {
		t.Fatalf("run: %d %s", status, jsonx.MarshalString(out))
	}
	if c := jsonx.MarshalString(out.Val("compactedCount")); c == "0" || c == "null" {
		t.Fatalf("nothing folded: %s", jsonx.MarshalString(out))
	}
	if got := th.types(); got != "context_compaction_started,context_compacted,context_usage_update" {
		t.Fatalf("broadcasts %s", got)
	}
	th.mu.Lock()
	started, done, usage := th.sent[0].data, th.sent[1].data, th.sent[2].data
	th.mu.Unlock()
	if started != `{"threadId":"t1","messageCount":8}` {
		t.Errorf("started %s", started)
	}
	// The "before" is the last assistant row's usage: 5000 + 120.
	if !strings.Contains(done, `"originalTokens":5120`) || !strings.Contains(done, `"success":true`) {
		t.Errorf("compacted %s", done)
	}
	saved, _ := out.Val("savedTokens").(float64)
	comp := 5120 - saved
	if !strings.Contains(usage, `"totalTokens":`+jsonx.MarshalString(comp)) || !strings.Contains(usage, `"contextWindow":2000`) {
		t.Errorf("usage %s (comp %v)", usage, comp)
	}
	pct := jsRound(comp/2000*100*10) / 10
	if !strings.Contains(usage, `"usagePercent":`+jsonx.MarshalString(pct)) {
		t.Errorf("usage percent %s want %v", usage, pct)
	}
	if comp <= 0 || comp != jsRound(comp) {
		t.Errorf("compacted tokens %v", comp)
	}
	if len(bodies) != 1 || !strings.Contains(bodies[0], `"marks":[`) || !strings.Contains(bodies[0], `"isCompactionIndicator\":true`) || !strings.Contains(bodies[0], `"originalTokens\":5120`) {
		t.Fatalf("persisted %v", bodies)
	}
	if len(persisted) != 1 || !strings.HasPrefix(persisted[0], "t1|t1--u0,t1--a0") || !strings.HasSuffix(persisted[0], "|clue") {
		t.Fatalf("persisted call %v", persisted)
	}

	// A failed write: a failed context_compacted and a 500.
	persistErr = errors.New("disk full")
	th.sent = nil
	plan, _ = r.PlanManualCompact("t1", g454Input(t))
	if status, out = plan.Run(context.Background()); status != 500 || out.Val("error") != "disk full" {
		t.Fatalf("failed write: %d %s", status, jsonx.MarshalString(out))
	}
	if !strings.Contains(th.sent[len(th.sent)-1].data, `"originalTokens":0,"compactedTokens":0,"compactedMessageCount":0,"success":false`) {
		t.Errorf("failed broadcast %v", th.sent)
	}
	persistErr = nil

	// Nothing to fold: two short messages under a roomy window.
	in := g454Input(t)
	in.Messages, in.Rows, in.Window = in.Messages[:2], in.Rows[:2], 1e6
	th.sent = nil
	bodies = nil
	plan, why = r.PlanManualCompact("t1", in)
	if plan == nil {
		t.Fatalf("short: %s", why)
	}
	if status, out = plan.Run(context.Background()); status != 200 || jsonx.MarshalString(out) != jsonx.MarshalString(NothingToCompact()) || len(bodies) != 0 {
		t.Fatalf("nothing: %d %s", status, jsonx.MarshalString(out))
	}
	if got := th.types(); got != "context_compaction_started,context_compacted" || !strings.Contains(th.sent[1].data, `"compactedMessageCount":0,"success":false`) {
		t.Errorf("nothing broadcasts %s %v", got, th.sent)
	}

	// Switches and missing pieces leave it to Node.
	t.Setenv("ALMA_NODE_COMPACT_MANUAL", "1")
	if _, why = r.PlanManualCompact("t1", g454Input(t)); why != "compact: Go compaction off" {
		t.Errorf("switch: %q", why)
	}
	t.Setenv("ALMA_NODE_COMPACT_MANUAL", "")
	t.Setenv("ALMA_NODE_COMPACT_CALLBACK", "1")
	if _, why = r.PlanManualCompact("t1", g454Input(t)); why != "compact: summary model not Go's" {
		t.Errorf("callback switch: %q", why)
	}
	t.Setenv("ALMA_NODE_COMPACT_CALLBACK", "")
	r.PresendPersisted = nil
	if _, why = r.PlanManualCompact("t1", g454Input(t)); why != "compact: no Go write" {
		t.Errorf("no write: %q", why)
	}
}

// G454: the usage-anchored "before" is the last assistant row with
// inputTokens; without one it is the estimate.
func TestG454ManualOriginal(t *testing.T) {
	row := func(s string) any {
		v, err := jsonx.Parse([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	rows := []any{
		row(`{"role":"assistant","metadata":{"usage":{"inputTokens":10,"outputTokens":2}}}`),
		row(`{"role":"user","metadata":{"usage":{"inputTokens":99}}}`),
		row(`{"role":"assistant","metadata":{"usage":{"inputTokens":0,"outputTokens":7}}}`),
		row(`{"role":"assistant"}`),
	}
	if got := manualOriginal(55, rows); got != 12 {
		t.Errorf("anchor %v", got)
	}
	if got := manualOriginal(55, rows[1:]); got != 55 {
		t.Errorf("estimate %v", got)
	}
	if got := manualOriginal(55, []any{row(`{"role":"assistant","metadata":{"usage":{"inputTokens":40}}}`)}); got != 40 {
		t.Errorf("no output tokens %v", got)
	}
}
