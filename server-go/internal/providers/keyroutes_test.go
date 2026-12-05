package providers

import (
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// Per-model API keys (alma-releases#894) are sealed in Node: a read blanks
// each route's key as provider-key-routes.ts publicKeyRoutes does, and a
// write of them defers to Node.
func TestKeyRoutesMaskedAndDeferred(t *testing.T) {
	c := columnByKey["keyRoutes"]
	if c.name != "key_routes" || c.kind != kKeyRoutes {
		t.Fatalf("keyRoutes column = %+v", c)
	}
	v, err := fromDriver(c, `[{"id":"r1","apiKey":"enc:c2VjcmV0","models":["gpt-4o"],"name":"GPT"},{"id":"r2","apiKey":"","models":[]}]`)
	if err != nil {
		t.Fatal(err)
	}
	got := jsonx.MarshalString(v)
	want := `[{"id":"r1","apiKey":"","models":["gpt-4o"],"name":"GPT","hasKey":true},{"id":"r2","apiKey":"","models":[],"hasKey":false}]`
	if got != want {
		t.Fatalf("masked = %s\nwant %s", got, want)
	}
	if v, err := fromDriver(c, nil); v != nil || err != nil {
		t.Fatalf("null column = %v, %v", v, err)
	}
	if _, ok := toDriver(c, []any{}); ok {
		t.Fatal("a keyRoutes write must defer to Node")
	}
	if _, ok := toDriver(c, "x"); ok {
		t.Fatal("a keyRoutes write must defer to Node")
	}
}
