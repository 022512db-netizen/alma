package toolgen

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// G370: an aihubmix tool model is built in Go once the catalog lookup is
// set: Responses for a model the catalog (or the row) says, chat otherwise,
// never the 128K-output beta; without the lookup it stays Node's.
func TestG370AihubmixToolModel(t *testing.T) {
	var mu sync.Mutex
	var path, appCode, beta string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.ReadAll(r.Body)
		mu.Lock()
		path, appCode, beta = r.URL.Path, r.Header.Get("App-Code"), r.Header.Get("Anthropic-Beta")
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/responses") {
			_, _ = io.WriteString(w, `{"id":"r","created_at":1,"model":"m","output":[{"type":"message","id":"msg","role":"assistant","content":[{"type":"output_text","text":"oa","annotations":[]}]}],"usage":{"input_tokens":4,"output_tokens":1}}`)
			return
		}
		_, _ = io.WriteString(w, chatOK)
	}))
	t.Cleanup(srv.Close)
	s, db := newService(t)
	add(t, db, "hub", "aihubmix", "sk-hub", srv.URL+"/v1", nil, "")
	add(t, db, "hubr", "aihubmix", "sk-hub", srv.URL+"/v1", nil, "is_response_api = 1")
	ctx := context.Background()

	SetAihubmixLookup(nil)
	if _, _, err := s.Text(ctx, "hub", "gpt-5-codex", "S", "q", Usage{Off: true}); NodeWhy(err) != "provider type aihubmix" {
		t.Fatalf("no lookup: %v", err)
	}

	var asked []string
	SetAihubmixLookup(func(_ context.Context, id string) bool {
		asked = append(asked, id)
		return id == "gpt-5-codex"
	})
	t.Cleanup(func() { SetAihubmixLookup(nil) })
	for _, c := range []struct{ provider, model, text, path string }{
		{"hub", "gpt-5-codex", "oa", "/v1/responses"},
		{"hub", "gpt-4o-mini", "  rewritten  ", "/v1/chat/completions"},
		{"hub", "claude-3-7-sonnet", "  rewritten  ", "/v1/chat/completions"},
		{"hubr", "gpt-4o-mini", "oa", "/v1/responses"},
	} {
		text, ok, err := s.Text(ctx, c.provider, c.model, "S", "q", Usage{Off: true})
		if errors.Is(err, ErrNode) || err != nil || !ok || text != c.text {
			t.Fatalf("%s %s: %q %v %v", c.provider, c.model, text, ok, err)
		}
		mu.Lock()
		if path != c.path || appCode != "OJQA1051" || beta != "" {
			t.Errorf("%s %s: %s app-code %q beta %q", c.provider, c.model, path, appCode, beta)
		}
		mu.Unlock()
	}
	if strings.Join(asked, ",") != "gpt-5-codex,gpt-4o-mini,claude-3-7-sonnet" {
		t.Errorf("asked %v", asked)
	}
}
