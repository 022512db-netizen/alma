package app

import (
	"reflect"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

func TestHdcLastTurn(t *testing.T) {
	items := []herdr.ChatItem{
		{ID: "u1", Kind: herdr.KindUser, Text: "fix the login"},
		{ID: "a1", Kind: herdr.KindAssistant, Text: "Looking."},
		{ID: "t1", Kind: herdr.KindTool},
		{ID: "a2", Kind: herdr.KindAssistant, Text: "Fixed. Want me to push it?"},
		{ID: "r1", Kind: herdr.KindRecap, Text: "recap"},
	}
	if id, reply, ask := hdcLastTurn(items); id != "a2" || reply != "Fixed. Want me to push it?" || ask != "fix the login" {
		t.Fatalf("got %q %q %q", id, reply, ask)
	}
	if id, _, _ := hdcLastTurn(append(items, herdr.ChatItem{ID: "u2", Kind: herdr.KindUser, Text: "push"})); id != "" {
		t.Fatal("the user spoke since: no turn to answer")
	}
	if id, _, _ := hdcLastTurn([]herdr.ChatItem{{ID: "a", Kind: herdr.KindAssistant, Text: "half", Streaming: true}}); id != "" {
		t.Fatal("a reply still being written is no turn yet")
	}
}

func TestHdcRepliesParse(t *testing.T) {
	got, made, off := hdcRepliesParse(map[string]any{"replies": []any{"Push it", " ", 3}, "made": true})
	if !reflect.DeepEqual(got, []string{"Push it"}) || !made || off {
		t.Fatalf("made: %q %v %v", got, made, off)
	}
	if _, made, off := hdcRepliesParse(map[string]any{"replies": []any{}, "made": false, "reason": "off"}); made || !off {
		t.Fatal("off")
	}
	if _, made, off := hdcRepliesParse(map[string]any{"replies": []any{}, "made": false, "reason": "no_model"}); made || off {
		t.Fatal("no_model falls back")
	}
}
