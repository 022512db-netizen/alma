package threadshttp

import (
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func TestOverheadMoved(t *testing.T) {
	meta := func(s string) any { v, _ := jsonx.Parse([]byte(s)); return v }
	for _, c := range []struct {
		meta   string
		tokens float64
		want   bool
	}{
		{`null`, 1000, true},
		{`{}`, 1000, true},
		{`{"fixedOverheadTokens":"1000"}`, 1000, true},
		{`{"fixedOverheadTokens":1000}`, 1200, false}, // 200: not more than max(200, 60)
		{`{"fixedOverheadTokens":1000}`, 1201, true},
		{`{"fixedOverheadTokens":20000}`, 21000, false}, // 5% of 21000 = 1050
		{`{"fixedOverheadTokens":20000}`, 21100, true},
	} {
		if got := overheadMoved(meta(c.meta), c.tokens); got != c.want {
			t.Errorf("%s %v: %v", c.meta, c.tokens, got)
		}
	}
}
