package server

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/nodechild"
)

// G369: a plugins read Go hands to Node says why, in fixed phrases.
func TestG369PluginsIdleWhy(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "plugins")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ALMA_USER_DATA_DIR", t.TempDir())
	t.Setenv("ALMA_PLUGINS_DIR", dir)
	s := &Server{Child: nodechild.New(nodechild.Config{Lazy: true})}
	why := func() string {
		t.Helper()
		_, w := s.pluginsIdleWhy(t.Context())
		return w
	}
	if w := why(); w != "" {
		t.Fatalf("no plugins: %q", w)
	}
	t.Setenv("ALMA_NODE_GEN_PLUGIN_SET", "1")
	if w := why(); w != "plugin set off" {
		t.Fatalf("kill switch: %q", w)
	}
	t.Setenv("ALMA_NODE_GEN_PLUGIN_SET", "")
	t.Setenv("ALMA_NODE_GEN_LAZY_PLUGINS", "1")
	if w := why(); w != "not idle" {
		t.Fatalf("lazy off: %q", w)
	}
	t.Setenv("ALMA_NODE_GEN_LAZY_PLUGINS", "")
	g361Plugin(t, dir, "cat", `{"id":"cat","name":"Cat","version":"1.0.0","main":"main.js","engines":{"alma":">=0.1"},"type":"theme","description":"Cat","author":"Ann"}`)
	if w := why(); w != "plugin set unknown" { // no database to read its row from
		t.Fatalf("no db: %q", w)
	}
	h := s.pluginsIdleRead(func() any { return nil })
	err := h(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/plugins/ui-host", nil), nil, false)
	if got := httpx.DeferWhy(err); got != "plugin set unknown" {
		t.Fatalf("ui-host: %q (%v)", got, err)
	}
}
