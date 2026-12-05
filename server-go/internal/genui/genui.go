// Package genui is the Go port of POST /api/generative-ui/document
// (electron/server.ts): assembleDocument(html, isDark === true) from
// shared/components/generative-ui/assemble-document.ts.
//
// With a boolean theme the document is a fixed prefix + html + a fixed
// suffix per theme (no theme override CSS). template.json holds them,
// generated from the TypeScript module by scripts/gen-genui-template.sh.
package genui

import (
	_ "embed"
	"encoding/json"
	"net/http"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
)

// Group is the route group's kill-switch name.
const Group = "generative-ui"

//go:embed template.json
var templateJSON []byte

type part struct {
	Prefix string `json:"prefix"`
	Suffix string `json:"suffix"`
}

var template = func() struct{ Light, Dark part } {
	var t struct {
		Light part `json:"light"`
		Dark  part `json:"dark"`
	}
	if err := json.Unmarshal(templateJSON, &t); err != nil || t.Light.Prefix == "" || t.Dark.Prefix == "" {
		panic("genui: bad template.json")
	}
	return struct{ Light, Dark part }{t.Light, t.Dark}
}()

// Assemble is assembleDocument(html, isDark).
func Assemble(html string, isDark bool) string {
	p := template.Light
	if isDark {
		p = template.Dark
	}
	return p.Prefix + html + p.Suffix
}

// Register adds the group's Go route.
func Register(r *router.Registry) {
	r.Handle(http.MethodPost, "/api/generative-ui/document", Group, true, document)
}

func document(w http.ResponseWriter, r *http.Request, raw []byte, over bool) error {
	body, ok := httpx.JSONBody(r, raw, over)
	if !ok {
		return httpx.ErrDefer
	}
	html, ok := body.Val("html").(string)
	if !ok {
		httpx.Error(w, r, 400, "html is required")
		return nil
	}
	out := jsonx.NewObject()
	out.Set("document", Assemble(html, body.Val("isDark") == true))
	httpx.JSON(w, r, 200, out)
	return nil
}
