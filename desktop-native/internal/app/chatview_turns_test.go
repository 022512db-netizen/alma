package app

import (
	"reflect"
	"strings"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// The message rail of a long Alma thread, read a page at a time: one mark
// per prompt on the whole path, not only on the pages held.

func cvtMsgs(spec string) []api.Message {
	var out []api.Message
	for _, f := range strings.Fields(spec) {
		role := "assistant"
		if f[0] == 'u' {
			role = "user"
		}
		if f[0] == 't' {
			role = "tool"
		}
		out = append(out, api.Message{ID: f, Message: api.UIMessage{Role: role, Parts: []api.Part{{Type: "text", Text: "m " + f}}}})
	}
	return out
}

func cvtSrv(ids ...string) []api.ThreadTurn {
	out := make([]api.ThreadTurn, len(ids))
	for i, id := range ids {
		out[i] = api.ThreadTurn{ID: id, Text: "s " + id}
	}
	return out
}

func cvtBuild(spec string, srv []api.ThreadTurn) ([]cvTurn, []string, []int) {
	return cvBuildTurns(cvtMsgs(spec), srv, nil, nil, nil)
}

func TestCvTurnsListEveryPromptThoughOnlyTheLastPageIsHeld(t *testing.T) {
	turns, ids, of := cvtBuild("u4 a4 u5 a5", cvtSrv("u1", "u2", "u3", "u4", "u5"))
	if want := []string{"u1", "u2", "u3", "u4", "u5"}; !reflect.DeepEqual(ids, want) {
		t.Fatalf("ids = %v", ids)
	}
	for i, want := range []int{-1, -1, -1, 0, 2} {
		if turns[i].msg != want {
			t.Fatalf("turn %d msg = %d, want %d", i, turns[i].msg, want)
		}
	}
	if turns[0].title != "s u1" || turns[3].title != "m u4" {
		t.Fatalf("titles = %q, %q", turns[0].title, turns[3].title)
	}
	if want := []int{3, 3, 4, 4}; !reflect.DeepEqual(of, want) {
		t.Fatalf("ofMsg = %v", of)
	}
}

func TestCvTurnsRepliesBeforeTheFirstHeldPromptEndTheTurnBefore(t *testing.T) {
	turns, ids, of := cvtBuild("a2 t2 a2b u3 a3", cvtSrv("u1", "u2", "u3"))
	if want := []string{"u1", "u2", "u3"}; !reflect.DeepEqual(ids, want) {
		t.Fatalf("ids = %v", ids)
	}
	if turns[1].msg != -1 || turns[1].body != "m a2 m a2b" {
		t.Fatalf("u2's turn = %+v", turns[1])
	}
	if want := []int{1, 1, 1, 2, 2}; !reflect.DeepEqual(of, want) {
		t.Fatalf("ofMsg = %v", of)
	}
}

func TestCvTurnsAPromptTheListHasNotCaughtUpWithStaysWhereItIs(t *testing.T) {
	_, ids, _ := cvtBuild("u2 a2 u3 u4 a4", cvtSrv("u1", "u2", "u3"))
	if want := []string{"u1", "u2", "u3", "u4"}; !reflect.DeepEqual(ids, want) {
		t.Fatalf("ids = %v", ids)
	}
	// One the list lacks between held ones (sent while it was asked for).
	_, ids, _ = cvtBuild("u2 ux u3", cvtSrv("u1", "u2", "u3"))
	if want := []string{"u1", "u2", "ux", "u3"}; !reflect.DeepEqual(ids, want) {
		t.Fatalf("ids = %v", ids)
	}
}

func TestCvTurnsAListOfAnotherPathIsLeftOut(t *testing.T) {
	_, ids, _ := cvtBuild("u8 a8 u9", cvtSrv("o1", "o2"))
	if want := []string{"u8", "u9"}; !reflect.DeepEqual(ids, want) {
		t.Fatalf("ids = %v", ids)
	}
	// A list entry past the first held prompt that is not held is stale
	// (the path moved): the held messages say what is there.
	turns, ids, _ := cvtBuild("u2 a2 u3", cvtSrv("u1", "u2", "gone", "u3"))
	if want := []string{"u1", "u2", "u3"}; !reflect.DeepEqual(ids, want) {
		t.Fatalf("ids = %v", ids)
	}
	if turns[2].msg != 2 {
		t.Fatalf("u3 msg = %d", turns[2].msg)
	}
}

func TestCvTurnsWithoutTheListTheHeldMessagesAreTheTurns(t *testing.T) {
	turns, ids, of := cvtBuild("t0 a0 u1 a1 u2", nil)
	if want := []string{"a0", "u1", "u2"}; !reflect.DeepEqual(ids, want) {
		t.Fatalf("ids = %v", ids)
	}
	if turns[0].msg != 1 || turns[0].body != "m a0" {
		t.Fatalf("leading turn = %+v", turns[0])
	}
	if want := []int{0, 0, 1, 1, 2}; !reflect.DeepEqual(of, want) {
		t.Fatalf("ofMsg = %v", of)
	}
}

func TestUx28StepsOntoATurnNotHeld(t *testing.T) {
	turns, _, of := cvtBuild("u3 a3 u4 a4", cvtSrv("u1", "u2", "u3", "u4"))
	// Reading u3 at the top: ↑ goes to u2, not held.
	if got, end := ux28TargetTurn(turns, of, 0, 3, false, -1, -1, -1); got != 1 || end {
		t.Fatalf("up = %d %v", got, end)
	}
	// While reading back to u2, ↑ steps on to u1 and ↓ comes back to u3.
	if got, _ := ux28TargetTurn(turns, of, 0, 3, false, -1, 1, -1); got != 0 {
		t.Fatalf("up from u2 = %d", got)
	}
	if got, _ := ux28TargetTurn(turns, of, 0, 3, false, -1, 1, 1); got != 2 {
		t.Fatalf("down from u2 = %d", got)
	}
	// The row form says nowhere for a turn not held.
	if row, _ := ux28Target(turns, of, 0, 3, false, -1, -1); row != -1 {
		t.Fatalf("row = %d", row)
	}
}
