package afterturn

import (
	"context"
	"errors"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// A row Write hands to Node (an image or file part) with no Node to write
// it still gets the card's state, through Go's quiet write (Discord:
// tangcuyu — Create answered 409 "No skill suggestion on this message").
func TestSuggestionStoreFallsBackToQuiet(t *testing.T) {
	var quiet []string
	s := &Service{
		Write: func(context.Context, string, *jsonx.Object) (bool, error) { return false, errors.New("defer") },
		WriteQuiet: func(_ context.Context, id string, _ *jsonx.Object) (bool, error) {
			quiet = append(quiet, id)
			return true, nil
		},
		Node: func(context.Context, *jsonx.Object) (*jsonx.Object, error) { return nil, errors.New("no node") },
	}
	patch := jsonx.NewObject()
	patch.Set("extractedSkill", jsonx.NewObject())
	s.store(context.Background(), "m1", patch)
	if s.write(context.Background(), "t", "m2", patch) || !s.storeQuiet(context.Background(), "m2", patch) {
		t.Fatal("write through Node should fail and the quiet write succeed")
	}
	if len(quiet) != 2 || quiet[0] != "m1" || quiet[1] != "m2" {
		t.Fatalf("quiet writes %v", quiet)
	}

	quiet = nil
	s.Write = func(context.Context, string, *jsonx.Object) (bool, error) { return true, nil }
	s.store(context.Background(), "m3", patch)
	if len(quiet) != 0 {
		t.Fatalf("a written row was written again: %v", quiet)
	}
}
