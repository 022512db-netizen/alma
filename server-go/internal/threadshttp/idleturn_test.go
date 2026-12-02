package threadshttp

import (
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func TestRevivePatch(t *testing.T) {
	obj := func(s string) any {
		v, err := jsonx.Parse([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	for _, c := range []struct {
		meta any
		want string // "" = nil
	}{
		{nil, ""},
		{obj(`[]`), ""},
		{obj(`{"gtdStatus":"inbox"}`), ""},
		{obj(`{"gtdStatus":"archived"}`), `{"gtdStatus":"inbox","archivedFrom":null}`},
		{obj(`{"gtdStatus":"archived","archivedFrom":"next"}`), `{"gtdStatus":"next","archivedFrom":null}`},
		{obj(`{"gtdStatus":"archived","archivedFrom":"archived"}`), `{"gtdStatus":"inbox","archivedFrom":null}`},
		{obj(`{"gtdStatus":"archived","archivedFrom":""}`), `{"gtdStatus":"inbox","archivedFrom":null}`},
		{obj(`{"gtdStatus":"archived","archivedFrom":7}`), `{"gtdStatus":"inbox","archivedFrom":null}`},
	} {
		p := revivePatch(c.meta)
		got := ""
		if p != nil {
			got = string(jsonx.Marshal(p))
		}
		if got != c.want {
			t.Errorf("%v: %s, want %s", c.meta, got, c.want)
		}
	}
}
