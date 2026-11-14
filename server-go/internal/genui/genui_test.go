package genui

import (
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

func TestAssemble(t *testing.T) {
	light, dark := Assemble("<p>hi</p>", false), Assemble("<p>hi</p>", true)
	if light == dark || !strings.Contains(light, "<p>hi</p>") || !strings.HasPrefix(light, "<!") || !strings.Contains(dark, "<p>hi</p>") {
		t.Fatal("documents")
	}
	if strings.Contains(light, "ALMA-GENUI-MARKER") || strings.Contains(dark, "ALMA-GENUI-MARKER") {
		t.Fatal("marker left in the template")
	}
}

func TestRoute(t *testing.T) {
	reg := router.New("")
	Register(reg)
	for _, b := range []string{`{}`, `{"html":1}`, `{"html":null}`} {
		if got := jsonx.MarshalString(routetest.Obj(t, reg, "POST", "/api/generative-ui/document", b, 400)); got != `{"error":"html is required"}` {
			t.Fatal(got)
		}
	}
	for _, c := range []struct {
		body string
		dark bool
	}{{`{"html":""}`, false}, {`{"html":"","isDark":"true"}`, false}, {`{"html":"","isDark":1}`, false}, {`{"html":"","isDark":true}`, true}} {
		got := routetest.Obj(t, reg, "POST", "/api/generative-ui/document", c.body, 200).Val("document")
		if got != Assemble("", c.dark) {
			t.Fatal(c.body)
		}
	}
}
