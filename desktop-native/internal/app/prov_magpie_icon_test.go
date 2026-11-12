package app

import "testing"

// The Magpie preset shows Magpie's mark, also when its row was saved
// without an icon; other providers keep theirs.
func TestProvMagpieIcon(t *testing.T) {
	if provMagpieIcon == nil {
		t.Fatal("Magpie's mark did not parse")
	}
	for _, c := range []struct{ id, icon, want string }{
		{"magpie", "", "magpie"},
		{"magpie", "OpenAI", "OpenAI"},
		{"cust-1", "", ""},
	} {
		if got := provIconFor(c.id, c.icon); got != c.want {
			t.Errorf("provIconFor(%q, %q) = %q, want %q", c.id, c.icon, got, c.want)
		}
	}
}
