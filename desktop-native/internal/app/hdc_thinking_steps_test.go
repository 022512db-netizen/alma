package app

import (
	"reflect"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// The agent's thinking stands between its calls, not folded in with them
// (Orz_C on X: an hour of DeepSeek's thinking in omp showed as "Ran 120
// commands" and the answer).
func TestHdcThinkingIsNotFoldedIntoTheCalls(t *testing.T) {
	tool := func(id string) herdr.ChatItem {
		return herdr.ChatItem{ID: id, Kind: herdr.KindTool, Tool: &herdr.ToolCall{ID: "k" + id, Name: "bash", Done: true}}
	}
	turn := []herdr.ChatItem{
		{ID: "u0", Kind: herdr.KindUser},
		{ID: "k0", Kind: herdr.KindThinking, Text: "first"},
		tool("t0"), tool("t1"),
		{ID: "k1", Kind: herdr.KindThinking, Text: "then"},
		tool("t2"),
		{ID: "a0", Kind: herdr.KindAssistant},
	}
	var got [][]string
	for _, g := range hdcStepGroups(turn) {
		var ids []string
		for _, it := range g {
			ids = append(ids, it.ID)
		}
		got = append(got, ids)
	}
	want := [][]string{{"u0"}, {"k0"}, {"t0", "t1"}, {"k1"}, {"t2"}, {"a0"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("groups = %v, want %v", got, want)
	}
	if pv := hdcThinkingPreview("**Reading** the diff first.\n\n  Then the tests.\n"); pv != "Reading the diff first. Then the tests." {
		t.Fatalf("preview = %q", pv)
	}
}
