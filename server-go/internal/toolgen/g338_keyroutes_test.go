package toolgen

import (
	"context"
	"encoding/base64"
	"errors"
	"testing"

	"github.com/yetone/alma/server-go/internal/providers"
)

// G338: the tool model on a key route sends the route's key; a key only
// Node opens wakes Node instead of sending the provider's.
func TestG338ToolModelKeyRoute(t *testing.T) {
	srv, got := upstream(t, func(string, string) (string, string, int) { return "application/json", chatOK, 200 })
	old := providers.KeyRoutesKey
	t.Cleanup(func() { providers.KeyRoutesKey = old })
	providers.KeyRoutesKey = func() string { return base64.StdEncoding.EncodeToString(make([]byte, 32)) } // made up
	s, db := newService(t)
	if _, err := db.Exec(`ALTER TABLE providers ADD COLUMN key_routes TEXT`); err != nil {
		t.Fatal(err)
	}
	electron := "enc:" + base64.StdEncoding.EncodeToString([]byte("v10xxxxxxxxxxxxxxxxxxxxxxxxxxxx"))
	add(t, db, "c", "custom", "own-key", srv.URL+"/v1", nil, `key_routes = '[{"id":"a","apiKey":"route-key","models":["m"]},{"id":"b","apiKey":"`+electron+`","models":["locked"]}]'`)
	for model, want := range map[string]string{"m": "Bearer route-key", "other": "Bearer own-key"} {
		got.auth = ""
		if _, ok, err := s.Text(context.Background(), "c", model, "SYS", "x", Usage{Off: true}); err != nil || !ok {
			t.Fatal(model, ok, err)
		}
		if got.auth != want {
			t.Errorf("%s: %q, want %q", model, got.auth, want)
		}
	}
	if _, _, err := s.Text(context.Background(), "c", "locked", "SYS", "x", Usage{Off: true}); !errors.Is(err, ErrNode) {
		t.Errorf("node-only key: %v", err)
	}
}
