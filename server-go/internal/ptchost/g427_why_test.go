package ptchost

import (
	"net/http"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// G427: a forward says why, once, and goes where NodeAs said.
func TestG427ForwardWhy(t *testing.T) {
	setHome(t)
	node := newFakeNode(t)
	addr := strings.TrimPrefix(node.srv.URL, "http://")
	h := New(func() string { t.Error("Node called with NodeAs set"); return "" }, "s3cret", http.DefaultTransport)
	var whys []string
	h.NodeAs = func(why string) string { whys = append(whys, why); return addr }
	reg := router.New("")
	h.Register(reg)
	id, token := h.Open(Context{})
	for _, name := range []string{"Bash", "mcp__my_server__search", "a.b/c@d", "x__y"} {
		body := `{"name":"` + name + `","args":{},"session":"` + id + `","token":"` + token + `"}`
		if w, err := routetest.Do(t, reg, "POST", "/api/tools/invoke", body); err != nil || w.Body.String() != `{"result":"ok"}` {
			t.Fatalf("%s: %v %q", name, err, w.Body.String())
		}
	}
	if w, err := routetest.Do(t, reg, "GET", "/api/tools/list?session="+id+"&token="+token, ""); err != nil || w.Body.String() != `{"tools":[]}` {
		t.Fatalf("list: %v %q", err, w.Body.String())
	}
	if got := strings.Join(whys, "|"); got != "almaTool Bash|almaTool mcp|almaTool other|almaTool other|listTools" {
		t.Fatal(got)
	}
	h.Close(id, 0)
}
