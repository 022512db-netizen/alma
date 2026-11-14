package themes

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// The catalog is generated from the JSON Node bundles; it must not drift.
func TestCatalogMatchesThemesJSON(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "src", "themes", "base46", "themes.json"))
	if err != nil {
		t.Skipf("themes.json not in this tree: %v", err)
	}
	v, err := jsonx.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	all := v.(*jsonx.Object)
	keys := all.Keys()
	if len(keys) != len(catalog) {
		t.Fatalf("themes.json has %d themes, catalog %d: regenerate catalog.go", len(keys), len(catalog))
	}
	for i, id := range keys {
		th, _ := all.Val(id).(*jsonx.Object)
		name, typ := id, "dark"
		if th != nil {
			if n := th.Val("name"); jsonx.Truthy(n) {
				name = n.(string)
			}
			if th.Val("type") == "light" {
				typ = "light"
			}
		}
		if e := catalog[i]; e.id != id || e.name != name || e.typ != typ {
			t.Errorf("catalog[%d] = %+v, themes.json has {%s %s %s}: regenerate catalog.go", i, e, id, name, typ)
		}
	}
}
