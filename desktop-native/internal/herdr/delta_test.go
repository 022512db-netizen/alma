package herdr

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

// TestApplySnapshotDeltaFixture applies the chain of deltas the server's
// diff made (electron/herdr/snapshotDelta.test.ts writes
// testdata/snapshot_deltas.json) and ends at the server's snapshot.
func TestApplySnapshotDeltaFixture(t *testing.T) {
	data, err := os.ReadFile("testdata/snapshot_deltas.json")
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Start  map[string]any   `json:"start"`
		Deltas []map[string]any `json:"deltas"`
		End    map[string]any   `json:"end"`
	}
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatal(err)
	}
	if len(f.Deltas) < 30 {
		t.Fatalf("only %d deltas in the fixture", len(f.Deltas))
	}
	s := f.Start
	for i, d := range f.Deltas {
		if d == nil {
			continue
		}
		next, ok := applySnapshotDelta(s, d)
		if !ok {
			t.Fatalf("delta %d refused: %v", i, d)
		}
		s = next
	}
	if !reflect.DeepEqual(s, f.End) {
		t.Fatalf("got %v\nwant %v", s, f.End)
	}
}

func TestApplySnapshotDeltaRefuses(t *testing.T) {
	pane := func(id string) map[string]any { return map[string]any{"pane_id": id} }
	prev := map[string]any{"panes": []any{pane("a"), pane("b")}, "focused_pane_id": "a"}
	for name, d := range map[string]map[string]any{
		"new entry without order": {"lists": map[string]any{"panes": map[string]any{"upsert": []any{pane("c")}}}},
		"order repeats":           {"lists": map[string]any{"panes": map[string]any{"order": []any{"a", "a"}}}},
		"order names a stranger":  {"lists": map[string]any{"panes": map[string]any{"order": []any{"a", "z"}}}},
		"unknown list":            {"lists": map[string]any{"nope": map[string]any{"remove": []any{"a"}}}},
		"upsert without id":       {"lists": map[string]any{"panes": map[string]any{"upsert": []any{map[string]any{}}}}},
		"set not a map":           {"set": []any{1}},
	} {
		if _, ok := applySnapshotDelta(prev, d); ok {
			t.Errorf("%s: applied", name)
		}
	}
	next, ok := applySnapshotDelta(prev, map[string]any{
		"unset": []any{"focused_pane_id"},
		"lists": map[string]any{"panes": map[string]any{"upsert": []any{pane("c")}, "remove": []any{"a"}, "order": []any{"c", "b"}}},
	})
	want := map[string]any{"panes": []any{pane("c"), pane("b")}}
	if !ok || !reflect.DeepEqual(next, want) {
		t.Fatalf("got %v %v, want %v", next, ok, want)
	}
	if len(prev["panes"].([]any)) != 2 || prev["focused_pane_id"] != "a" {
		t.Fatalf("prev changed: %v", prev)
	}
}
