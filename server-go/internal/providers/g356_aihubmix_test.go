package providers

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// ahmCaps is fakeCaps with an AIHubMix catalog.
type ahmCaps struct {
	fakeCaps
	names map[string][2]string
}

func (a ahmCaps) AihubmixMeta(_ context.Context, id string) (string, string, bool) {
	e, ok := a.names[id]
	return e[0], e[1], ok
}

// G356: AIHubMix's model list is fetched in Go: the APP-Code header, names
// and descriptions from the catalog, the fixed list on any failure.
func TestG356AihubmixFetch(t *testing.T) {
	r := newRig(t)
	r.svc.Caps = ahmCaps{names: map[string][2]string{"gpt-x": {"GPT X", "Fast"}, "bare": {"", ""}}}
	body := `{"data":[{"id":"gpt-x","owned_by":"o"},{"id":"bare"},{"id":"other"}]}`
	status := 200
	r.up.handle = func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path != "/v1/models" {
			w.WriteHeader(404)
			return
		}
		w.WriteHeader(status)
		w.Write([]byte(body))
	}
	r.insert(t, map[string]any{"id": "ah", "type": "aihubmix", "apiKey": "ah-k", "baseURL": r.url + "/v1//"})
	code, o := r.fetchModels(t, "ah")
	if code != 200 || jsonx.MarshalString(o.Val("data")) != `["gpt-x","bare","other"]` {
		t.Fatalf("fetch: %d %s", code, jsonx.MarshalString(o))
	}
	stored := r.stored(t, "ah")
	for _, want := range []string{
		`{"id":"gpt-x","name":"GPT X","description":"Fast","capabilities":{"auto":"aihubmix:gpt-x"}}`,
		`{"id":"bare","name":"bare","capabilities":{"auto":"aihubmix:bare"}}`,
		`{"id":"other","name":"other","capabilities":{"auto":"aihubmix:other"}}`,
	} {
		if !strings.Contains(stored, want) {
			t.Errorf("stored lacks %s in %s", want, stored)
		}
	}
	if m := jsonx.MarshalString(o.Val("models")); !strings.Contains(m, `{"id":"gpt-x","name":"GPT X","description":"Fast","capabilities":`) {
		t.Errorf("models %s", m)
	}
	q := r.up.take()
	if len(q) != 1 || q[0].Header.Get("Authorization") != "Bearer ah-k" || q[0].Header.Get("APP-Code") != "OJQA1051" {
		t.Fatalf("requests %d %v", len(q), q)
	}

	// No data: an empty list.
	body = `{"object":"list"}`
	if code, o = r.fetchModels(t, "ah"); code != 200 || jsonx.MarshalString(o.Val("data")) != `[]` {
		t.Fatalf("empty: %d %s", code, jsonx.MarshalString(o))
	}
	// Failures: the fixed list.
	fallback := `["gpt-4o-mini","gpt-4o","claude-3-5-sonnet-20241022","gemini-1.5-pro","deepseek-chat"]`
	for _, tc := range []struct {
		status int
		body   string
	}{{500, `{}`}, {200, `null`}, {200, `<html>`}, {200, `{"data":{"id":"x"}}`}, {200, `{"data":[null]}`}} {
		status, body = tc.status, tc.body
		if code, o = r.fetchModels(t, "ah"); code != 200 || jsonx.MarshalString(o.Val("data")) != fallback {
			t.Fatalf("%d %s: %d %s", tc.status, tc.body, code, jsonx.MarshalString(o))
		}
	}
	// A model without a string id stays with Node.
	status, body = 200, `{"data":[{"id":5}]}`
	if _, err := r.do(t, "POST", "/api/providers/ah/models/fetch", ""); err == nil {
		t.Fatal("non-string id answered")
	}
}

func TestG356AihubmixBase(t *testing.T) {
	for in, want := range map[string]string{
		"":                            AihubmixOpenAIBaseURL,
		" https://aihubmix.com/ ":     AihubmixOpenAIBaseURL,
		"https://aihubmix.com/v1//":   AihubmixOpenAIBaseURL,
		"https://example.invalid/v1/": "https://example.invalid/v1",
	} {
		if got := AihubmixOpenAIBase(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}
