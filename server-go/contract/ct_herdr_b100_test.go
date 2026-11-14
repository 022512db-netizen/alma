//go:build contract

package contract

import (
	"reflect"
	"strings"
	"testing"
)

// B100: Herdr Core's setup routes and POST /api/herdr/open-url. Nothing
// here installs, starts or opens anything: install and start are called
// only when the session has no setup (the 400), and open-url only with
// what it refuses.
func TestCtHerdrB100(t *testing.T) {
	c := newClient(t)
	// route: GET /api/herdr/setup
	st := c.get("/api/herdr/setup").Want(200).Obj()
	if _, ok := st["online"].(bool); !ok {
		t.Fatalf("setup: %v", st)
	}
	if _, ok := st["phase"].(string); !ok {
		t.Fatalf("setup phase: %v", st)
	}
	if st["phase"] == "unsupported" {
		unsupported := map[string]any{"error": map[string]any{"code": "unsupported", "message": "not available in this session"}}
		// route: POST /api/herdr/setup/install
		// route: POST /api/herdr/setup/start
		for _, a := range []string{"install", "start"} {
			if got := c.post("/api/herdr/setup/"+a, map[string]any{}).Want(400).Obj(); !reflect.DeepEqual(got, unsupported) {
				t.Fatalf("%s: %v", a, got)
			}
		}
	} else {
		t.Logf("setup present (%v): install/start not called", st["phase"])
	}

	// route: POST /api/herdr/open-url
	refused := map[string]any{"error": map[string]any{"code": "bad_request", "message": "expected {url} with an http(s) link"}}
	for _, body := range []any{
		map[string]any{},
		map[string]any{"url": nil},
		map[string]any{"url": 5},
		map[string]any{"url": ""},
		map[string]any{"url": "file:///etc/passwd"},
		map[string]any{"url": "javascript:alert(1)"},
		map[string]any{"url": "-a Calculator"},
		map[string]any{"url": "mailto:x@y.z", "chrome": true},
		map[string]any{"url": "https://a.test/" + strings.Repeat("x", 8192)},
	} {
		if got := c.post("/api/herdr/open-url", body).Want(400).Obj(); !reflect.DeepEqual(got, refused) {
			t.Errorf("%v: %v", body, got)
		}
	}
}
