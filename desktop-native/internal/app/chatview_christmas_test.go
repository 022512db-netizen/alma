package app

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// Both markers are the stocking: the tag servers ask for since 0.4.3014 and
// the arrow older ones do.
func TestChristmasMarkers(t *testing.T) {
	for in, want := range map[string][]string{
		"<span christmas>\n\nHi":          {"", "\n\nHi"},
		"<span christmas></span>Hi":       {"", "Hi"},
		"<--Christmas-->\nHi":             {"", "\nHi"},
		"<!--Christmas-->Hi":              {"", "Hi"},
		"Hi <--Christmas--> there":        {"Hi ", " there"},
		"Merry Christmas <span>x</span>!": {"Merry Christmas <span>x</span>!"},
	} {
		if got := cvChristmasSplit(in); !slices.Equal(got, want) {
			t.Errorf("%q splits into %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]bool{
		"<": true, "<span chr": true, "<--Chris": true, "<span christmas>": true,
		"": false, "<b": false, "<span christmas>\nHi": false, "Hi": false,
	} {
		if got := cvXmasPartial(in); got != want {
			t.Errorf("partial %q = %v", in, got)
		}
	}
	var m api.Message
	if err := json.Unmarshal([]byte(`{"id":"m","message":{"role":"assistant","parts":[{"type":"text","text":"<span christmas>\n\nMerry Christmas!"}]}}`), &m); err != nil {
		t.Fatal(err)
	}
	if got := n3aPlainText(&m); got != "Merry Christmas!" {
		t.Errorf("copied as %q", got)
	}

	// A bot's bubble waits for a marker still being written, and is there
	// for a finished one with no words.
	for _, tc := range []struct {
		text, state string
		want        bool
	}{{"<span chr", "streaming", false}, {"<", "done", true}, {"<span christmas>", "done", true}, {"Hi", "streaming", true}} {
		var b api.Message
		b.Message.Parts = []api.Part{{Type: "text", Text: tc.text, State: tc.state}}
		b.Message.Role = "assistant"
		if got := botIMHasBubble(&b); got != tc.want {
			t.Errorf("a bubble for %q (%s) = %v", tc.text, tc.state, got)
		}
	}
}
