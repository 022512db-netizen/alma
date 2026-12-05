// Package themes is the Go port of GET /api/themes: the bundled base46
// theme catalog (shared/themes/base46/themes.json, compiled into Node's
// bundle), as {themes: [{id, name, type}]} in the file's order.
package themes

import (
	"net/http"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
)

// Group is the route group's kill-switch name.
const Group = "themes"

type entry struct{ id, name, typ string }

// body is the response, built once.
var body = func() []byte {
	list := make([]any, 0, len(catalog))
	for _, e := range catalog {
		o := jsonx.NewObject()
		o.Set("id", e.id)
		o.Set("name", e.name)
		o.Set("type", e.typ)
		list = append(list, o)
	}
	out := jsonx.NewObject()
	out.Set("themes", list)
	return jsonx.Marshal(out)
}()

// Register adds the group's route.
func Register(r *router.Registry) {
	r.Handle(http.MethodGet, "/api/themes", Group, false, func(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
		httpx.Send(w, r, 200, "application/json; charset=utf-8", body)
		return nil
	})
}
