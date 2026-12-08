package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// Discord (Kotori0629): a background subagent's Task card fills from its
// transcript once the turn's stream is over.
func TestTkSubagentRun(t *testing.T) {
	var gotPath, gotSince string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotSince = r.URL.Path, r.URL.Query().Get("since")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"found":true,"finished":false,"parts":[{"type":"reasoning","text":"List first."},{"type":"dynamic-tool","toolName":"Bash","toolCallId":"toolu_ls","state":"output-available","input":{"command":"ls"},"output":"a.txt"}]}`))
	}))
	defer srv.Close()
	r, err := NewClient(srv.URL).TkSubagentRun(t.Context(), "toolu_task", 1700000000000)
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/api/acp/subagents/toolu_task" || gotSince != "1700000000000" {
		t.Fatalf("request %s since=%s", gotPath, gotSince)
	}
	if !r.Found || r.Finished || len(r.Parts) != 2 {
		t.Fatalf("run = %+v", r)
	}
	if p := r.Parts[0]; p.Type != "reasoning" || p.Text != "List first." {
		t.Fatalf("part 0 = %+v", p)
	}
	if p := r.Parts[1]; p.Type != "dynamic-tool" || p.ToolName != "Bash" || p.ToolCallID != "toolu_ls" || p.State != "output-available" || string(p.Output) != `"a.txt"` {
		t.Fatalf("part 1 = %+v", p)
	}
}
