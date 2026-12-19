package memplatform

import "testing"

func TestForID(t *testing.T) {
	for _, c := range []struct{ mapped, id, want string }{
		{"feishu", "123", "feishu"},
		{"", "1186262346839560192", "discord"},
		{"", "123456789", "telegram"},
	} {
		if got := ForID(c.mapped, c.id); got != c.want {
			t.Errorf("ForID(%q, %q) = %q, want %q", c.mapped, c.id, got, c.want)
		}
	}
}
