package herdr

import (
	"fmt"
	"testing"
)

// Live items are appended without copying the session, and a state handed
// out earlier never changes under its reader.
func TestChatStoreUpsertedKeepsStates(t *testing.T) {
	s := &ChatStore{}
	var list []ChatItem
	for i := 0; i < 1000; i++ {
		list = append(list, ChatItem{ID: fmt.Sprint(i), Kind: KindAssistant, Text: "old"})
	}
	cur := s.indexed(list)
	held := cur

	// New items only: the same array, grown in place past what held reads.
	cur = s.upserted(cur, []ChatItem{{ID: "n1", Text: "a"}, {ID: "n2", Text: "b"}, {ID: "n1", Text: "a2"}})
	if len(cur) != 1002 || cur[1000].Text != "a2" || cur[1001].Text != "b" {
		t.Fatalf("appended: len %d, %q %q", len(cur), cur[1000].Text, cur[1001].Text)
	}
	if len(held) != 1000 || held[999].Text != "old" {
		t.Fatalf("an earlier state changed: len %d", len(held))
	}
	// A thousand live items move the array only as append grows it.
	moves := 0
	for i := 0; i < 1000; i++ {
		before := &cur[0]
		cur = s.upserted(cur, []ChatItem{{ID: fmt.Sprint("m", i)}})
		if &cur[0] != before {
			moves++
		}
	}
	if len(cur) != 2002 || s.index["m999"] != 2001 || moves > 8 {
		t.Fatalf("after 1000 live items: len %d, index %d, the array moved %d times", len(cur), s.index["m999"], moves)
	}

	// An item already there is replaced in a copy.
	shared := cur
	cur = s.upserted(cur, []ChatItem{{ID: "5", Text: "new"}, {ID: "z"}})
	if cur[5].Text != "new" || shared[5].Text != "old" {
		t.Fatalf("replaced in place: now %q, the earlier state %q", cur[5].Text, shared[5].Text)
	}
	if len(cur) != 2003 || s.index["z"] != 2002 {
		t.Fatalf("after a replace: len %d", len(cur))
	}
}
