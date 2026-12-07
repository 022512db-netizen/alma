package app

import (
	"reflect"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// The agent's thinking stands between its calls, not folded in with them
// (Orz_C on X: an hour of DeepSeek's thinking in omp showed as "Ran 120
// commands" and the answer): each leads the calls after it, on one line
// with them (Discord: czr), and a thinking with no calls after it stands
// alone.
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
		{ID: "k2", Kind: herdr.KindThinking, Text: "last"},
	}
	var got [][]string
	for _, g := range hdcStepGroups(turn) {
		var ids []string
		for _, it := range g {
			ids = append(ids, it.ID)
		}
		got = append(got, ids)
	}
	want := [][]string{{"u0"}, {"k0", "t0", "t1"}, {"k1", "t2"}, {"a0"}, {"k2"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("groups = %v, want %v", got, want)
	}
}
