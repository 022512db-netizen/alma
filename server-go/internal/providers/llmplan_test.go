package providers

import (
	"context"
	"database/sql"
	"testing"
)

// A model call (StreamRequest.LLM) runs under network.llmTimeout with no
// transport retries, not the general 30s timer and its 3 retries: under
// those a reasoning model's non-streaming answer (no header until it is
// done) was cancelled at 30s and asked again, four times a call
// (X: @AnderLu29 — a 499 every ~30s).
func TestPlanLLMDefaults(t *testing.T) {
	r := newRig(t)
	set := func(network string) {
		if _, err := r.db.Exec(`INSERT OR REPLACE INTO app_settings (id, settings_data) VALUES ('default', ?)`, `{"network":`+network+`}`); err != nil {
			t.Fatal(err)
		}
	}
	st := &Streamer{DB: func() *sql.DB { return r.db }}
	plan := func(req StreamRequest) *streamPlan {
		t.Helper()
		req.URL = r.url + "/v1/chat/completions"
		p, err := st.plan(context.Background(), false, req)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	f := func(v float64) *float64 { return &v }
	n := func(v int) *int { return &v }

	set(`{"timeout":30000,"retryAttempts":3,"llmTimeout":600000}`)
	if p := plan(StreamRequest{}); p.timeoutMs != 30000 || p.retries != 3 || p.perReq {
		t.Fatalf("plain: %v %d %v", p.timeoutMs, p.retries, p.perReq)
	}
	if p := plan(StreamRequest{LLM: true}); p.timeoutMs != 600000 || p.retries != 0 || !p.perReq {
		t.Fatalf("LLM: %v %d %v, want 600000 0 true", p.timeoutMs, p.retries, p.perReq)
	}
	// A call's own timeout and retries still win.
	if p := plan(StreamRequest{LLM: true, TimeoutMs: f(45000), Retries: n(2)}); p.timeoutMs != 45000 || p.retries != 2 {
		t.Fatalf("LLM own: %v %d", p.timeoutMs, p.retries)
	}
	// llmTimeout 0 is no header timer.
	set(`{"llmTimeout":0}`)
	if p := plan(StreamRequest{LLM: true}); p.timeoutMs != 0 {
		t.Fatalf("llmTimeout 0: %v", p.timeoutMs)
	}
	// No setting: the 300s default.
	set(`{}`)
	if p := plan(StreamRequest{LLM: true}); p.timeoutMs != 300000 || p.retries != 0 {
		t.Fatalf("default: %v %d", p.timeoutMs, p.retries)
	}
}
