package legion

import (
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// This computer is "" in the bases list; picked as the base it is kept
// apart from auto, which it read back as (yetone/alma-releases#951).
func TestOrdersBaseHere(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{`{"base":""}`, "here"},
		{`{"base":"  "}`, "here"},
		{`{"base":"here"}`, "here"},
		{`{"base":"local"}`, "here"},
		{`{"base":"LOCAL"}`, "here"},
		{`{"base":"this"}`, "here"},
		{`{"base":"auto"}`, "auto"},
		{`{"base":"AUTO"}`, "auto"},
		{`{"base":"c1"}`, "c1"},
		{`{}`, "auto"},
	} {
		v, err := jsonx.Parse([]byte(c.in))
		if err != nil {
			t.Fatal(err)
		}
		if got := ordersOf(v.(*jsonx.Object)).Base; got != c.want {
			t.Errorf("%s: base %q, want %q", c.in, got, c.want)
		}
	}
}
