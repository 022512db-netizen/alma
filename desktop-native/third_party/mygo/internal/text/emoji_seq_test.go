package text

import (
	"reflect"
	"testing"
)

func TestEmojiSeqs(t *testing.T) {
	for _, c := range []struct {
		in   string
		want [][2]int
	}{
		{"1️⃣ 這個", [][2]int{{0, 3}}},
		{"a 2⃣ b", [][2]int{{2, 4}}},
		{"#️⃣*️⃣", [][2]int{{0, 3}, {3, 6}}},
		{"❤️ ok", [][2]int{{0, 2}}},
		{"©️", [][2]int{{0, 2}}},
		{"1️", nil},
		{"12 345", nil},
		{"❤ plain", nil},
		{"️⃣", nil},
	} {
		if got := emojiSeqs([]rune(c.in)); !reflect.DeepEqual(got, c.want) {
			t.Errorf("emojiSeqs(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}
