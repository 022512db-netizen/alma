package herdrtranscript

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func writeTempTranscript(t *testing.T, name, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLatestTodosClaudeBeyondPageAndSidechain(t *testing.T) {
	var b strings.Builder
	b.WriteString(`{"type":"assistant","uuid":"a1","message":{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"TodoWrite","input":{"todos":[{"content":"Old","status":"pending"}]}}]}}` + "\n")
	b.WriteString(`{"type":"assistant","uuid":"a2","message":{"role":"assistant","content":[{"type":"tool_use","id":"t2","name":"TodoWrite","input":{"todos":[{"content":"Step 1","status":"completed"},{"content":"Step 2","status":"in_progress","activeForm":"Working on step 2"},{"content":"Step 3","status":"pending"}]}}]}}` + "\n")
	// Sidechain TodoWrite must be ignored for main transcripts.
	b.WriteString(`{"type":"assistant","isSidechain":true,"uuid":"s1","message":{"role":"assistant","content":[{"type":"tool_use","id":"ts1","name":"TodoWrite","input":{"todos":[{"content":"Subagent task","status":"in_progress"}]}}]}}` + "\n")
	// Pad beyond ReadBefore's initial chunk for want=5 (64 KB) so the latest page omits TodoWrite.
	pad := strings.Repeat("x", 1600)
	for range 80 {
		b.WriteString(`{"type":"assistant","uuid":"pad","message":{"role":"assistant","content":[{"type":"text","text":"` + pad + `"}]}}` + "\n")
	}

	tr := &Transcript{Path: writeTempTranscript(t, "claude.jsonl", b.String()), Format: Claude}
	page, err := tr.ReadBefore(-1, 5)
	if err != nil {
		t.Fatal(err)
	}
	if page.Start == 0 {
		t.Fatalf("expected latest page to start past beginning, got start=0")
	}
	if _, ok := ExtractTodosFromItems(page.Items); ok {
		t.Fatalf("expected latest page not to contain TodoWrite")
	}

	got, err := tr.LatestTodos()
	if err != nil {
		t.Fatal(err)
	}
	want := []TodoItem{
		{Content: "Step 1", Status: "completed"},
		{Content: "Step 2", Status: "in_progress", ActiveForm: "Working on step 2"},
		{Content: "Step 3", Status: "pending"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("LatestTodos = %#v, want %#v", got, want)
	}
}

func TestLatestTodosClaudeExplicitClear(t *testing.T) {
	raw := strings.Join([]string{
		`{"type":"assistant","uuid":"a1","message":{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"TodoWrite","input":{"todos":[{"content":"Keep","status":"pending"}]}}]}}`,
		`{"type":"assistant","uuid":"a2","message":{"role":"assistant","content":[{"type":"tool_use","id":"t2","name":"TodoWrite","input":{"todos":[]}}]}}`,
	}, "\n") + "\n"
	tr := &Transcript{Path: writeTempTranscript(t, "clear.jsonl", raw), Format: Claude}
	got, err := tr.LatestTodos()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("expected empty todos after explicit clear, got %#v", got)
	}
}

func TestLatestTodosCodexUpdatePlan(t *testing.T) {
	raw := strings.Join([]string{
		`{"timestamp":"2026-10-29T00:00:17Z","type":"response_item","payload":{"type":"function_call","id":"f1","name":"update_plan","arguments":"{\"plan\":[{\"step\":\"Inspect\",\"status\":\"completed\"},{\"step\":\"Build\",\"status\":\"in_progress\"},{\"step\":\"Verify\",\"status\":\"pending\"}]}","call_id":"c1"}}`,
	}, "\n") + "\n"
	tr := &Transcript{Path: writeTempTranscript(t, "codex.jsonl", raw), Format: Codex}
	got, err := tr.LatestTodos()
	if err != nil {
		t.Fatal(err)
	}
	want := []TodoItem{
		{Content: "Inspect", Status: "completed"},
		{Content: "Build", Status: "in_progress"},
		{Content: "Verify", Status: "pending"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("codex LatestTodos = %#v, want %#v", got, want)
	}
}

func TestLatestTodosPiOmpPhases(t *testing.T) {
	tr := &Transcript{Path: filepath.Join("testdata", "fixtures", "omp.jsonl"), Format: Pi}
	got, err := tr.LatestTodos()
	if err != nil {
		t.Fatal(err)
	}
	want := []TodoItem{
		{Content: "Item one", Status: "completed"},
		{Content: "Item two", Status: "in_progress"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("omp LatestTodos = %#v, want %#v", got, want)
	}
}

func TestLatestTodosAgyUpdateStepsWithRewind(t *testing.T) {
	raw := strings.Join([]string{
		`{"step_index":0,"type":"USER_INPUT","created_at":"2026-12-01T00:00:00Z","content":"hi"}`,
		`{"step_index":1,"type":"PLANNER_RESPONSE","created_at":"2026-12-01T00:00:01Z","tool_calls":[{"name":"update_steps","args":{"steps":[{"title":"Plan","status":"done"},{"title":"Code","status":"in_progress"}]}}]}`,
		`{"step_index":2,"type":"PLANNER_RESPONSE","created_at":"2026-12-01T00:00:02Z","tool_calls":[{"name":"update_steps","args":{"steps":[{"title":"Abandoned","status":"pending"}]}}]}`,
		`{"step_index":2,"type":"USER_INPUT","created_at":"2026-12-01T00:00:03Z","content":"rewound"}`,
	}, "\n") + "\n"
	tr := &Transcript{Path: writeTempTranscript(t, "agy.jsonl", raw), Format: Agy}
	got, err := tr.LatestTodos()
	if err != nil {
		t.Fatal(err)
	}
	want := []TodoItem{
		{Content: "Plan", Status: "completed"},
		{Content: "Code", Status: "in_progress"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("agy LatestTodos = %#v, want %#v", got, want)
	}
}

func TestExtractTodosSkipsInFlightEmptyTodoCall(t *testing.T) {
	items := []*Item{
		{ID: "1", Kind: "tool", Tool: newTool("id", "c1", "name", "TodoWrite", "input", obj("todos", []any{obj("content", "Keep", "status", "in_progress")}), "done", true)},
		// Mirrors omp's in-flight todo(op="done") before toolResult populates details.phases.
		{ID: "2", Kind: "tool", Tool: newTool("id", "c2", "name", "TodoWrite", "input", obj("todos", []any{}), "done", false)},
	}
	got, ok := ExtractTodosFromItems(items)
	if !ok || len(got) != 1 || got[0].Content != "Keep" {
		t.Fatalf("ExtractTodosFromItems = %#v, %v", got, ok)
	}
}
