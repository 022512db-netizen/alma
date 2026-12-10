package server

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// A turn nobody picked a model for keeps a thread's plugin model: the
// enabled list holds the plugin providers' models after the database ones,
// as Node's listEnabledModelStrings (Discord: ajia).
func TestPluginModelStrings(t *testing.T) {
	answer := `{"data":[{"providerId":"plugin:openai-codex-auth:openai-codex","id":"gpt-5.5"},{"providerId":"p2","id":""},{"providerId":"","id":"x"},"bad",{"providerId":"p3","id":"m"}]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/__alma_go/plugin-models" {
			http.Error(w, "unexpected "+r.URL.Path, 500)
			return
		}
		io.WriteString(w, answer)
	}))
	defer srv.Close()
	s := &Server{Bridge: nodebridge.New(func() string { return strings.TrimPrefix(srv.URL, "http://") }, "s")}
	got := s.pluginModelStrings(context.Background())
	if strings.Join(got, ",") != "plugin:openai-codex-auth:openai-codex:gpt-5.5,p3:m" {
		t.Fatalf("plugin models %q", got)
	}

	// Node unreachable: none, as Node only warns.
	down := &Server{Bridge: nodebridge.New(func() string { return "127.0.0.1:1" }, "s")}
	if got := down.pluginModelStrings(context.Background()); len(got) != 0 {
		t.Fatalf("a failed read listed %q", got)
	}
	if got := (&Server{}).pluginModelStrings(context.Background()); got != nil {
		t.Fatalf("no bridge listed %q", got)
	}
}
