package providers

import (
	"net/http"
	"sort"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// G353: OpenRouter's model list is fetched in Go — both catalogs merged by
// id, the catalog's context and modalities over the capabilities lookup,
// one failing catalog is enough, both failing falls back.
func TestG353OpenRouterFetch(t *testing.T) {
	r := newRig(t)
	images := 200
	r.up.handle = func(w http.ResponseWriter, req *http.Request) {
		switch req.URL.Path {
		case "/api/v1/models":
			w.Write([]byte(`{"data":[` +
				`{"id":"openai/gpt-x","name":"GPT X","context_length":128000,"architecture":{"input_modalities":["text","image"],"output_modalities":["text"]}},` +
				`{"id":"google/nano","name":"Nano","context_length":0},` +
				`null,{"id":""},` +
				`{"id":"meta/llama"}]}`))
		case "/api/v1/images/models":
			w.WriteHeader(images)
			w.Write([]byte(`{"data":[{"id":"google/nano","name":"","context_length":32768,"architecture":{"output_modalities":["image"]}},{"id":"bfl/flux","name":"Flux","architecture":{"output_modalities":["image"]}}]}`))
		default:
			w.WriteHeader(404)
		}
	}
	r.insert(t, map[string]any{"id": "or", "type": "openrouter", "apiKey": "or-k", "baseURL": r.url + "/api/v1/", "customHeaders": `{"HTTP-Referer":"https://example.invalid"}`})
	code, o := r.fetchModels(t, "or")
	if code != 200 || jsonx.MarshalString(o.Val("data")) != `["openai/gpt-x","google/nano","meta/llama","bfl/flux"]` {
		t.Fatalf("fetch: %d %s", code, jsonx.MarshalString(o))
	}
	models := jsonx.MarshalString(o.Val("models"))
	for _, want := range []string{
		`{"id":"openai/gpt-x","name":"GPT X","capabilities":{"auto":"openrouter:openai/gpt-x","contextWindow":128000,"vision":true,"merged":true}`,
		`{"id":"google/nano","name":"Nano","capabilities":{"auto":"openrouter:google/nano","contextWindow":32768,"imageOutput":true,"merged":true}`,
		`{"id":"meta/llama","name":"meta/llama","capabilities":{"auto":"openrouter:meta/llama","merged":true}`,
		`{"id":"bfl/flux","name":"Flux","capabilities":{"auto":"openrouter:bfl/flux","imageOutput":true,"merged":true}`,
	} {
		if !strings.Contains(models, want) {
			t.Errorf("missing %s in %s", want, models)
		}
	}
	q := r.up.take()
	var paths []string
	for _, x := range q {
		paths = append(paths, x.URL.Path)
		if x.Header.Get("Authorization") != "Bearer or-k" || x.Header.Get("HTTP-Referer") != "https://example.invalid" {
			t.Errorf("headers %v", x.Header)
		}
	}
	sort.Strings(paths)
	if strings.Join(paths, " ") != "/api/v1/images/models /api/v1/models" {
		t.Fatalf("requests %v", paths)
	}

	// One catalog failing: the other is enough.
	images = 404
	if code, o = r.fetchModels(t, "or"); code != 200 || jsonx.MarshalString(o.Val("data")) != `["openai/gpt-x","google/nano","meta/llama"]` {
		t.Fatalf("partial: %d %s", code, jsonx.MarshalString(o))
	}
	r.up.take()

	// Both failing: the fixed fallback list.
	r.up.handle = func(w http.ResponseWriter, req *http.Request) { w.WriteHeader(500) }
	if code, o = r.fetchModels(t, "or"); code != 200 || jsonx.MarshalString(o.Val("data")) != `["openai/gpt-4o-mini","openai/gpt-4o","anthropic/claude-3.5-sonnet","google/gemini-pro-1.5"]` {
		t.Fatalf("fallback: %d %s", code, jsonx.MarshalString(o))
	}
}

func TestG353OpenRouterMerge(t *testing.T) {
	cat := func(s string) []any {
		v, err := jsonx.Parse([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		return v.([]any)
	}
	// A truthy non-string id, or modalities that are not an array: Node's
	// answer for these is not reproduced.
	for _, bad := range []string{`[{"id":5}]`, `[{"id":"a","architecture":{"input_modalities":"image"}}]`, `[{"id":"a","architecture":{"output_modalities":{}}}]`} {
		if _, err := mergeOpenRouter([][]any{cat(bad)}); err != errDefer {
			t.Errorf("%s: %v", bad, err)
		}
	}
	// null modalities and a non-object architecture read as none.
	m, err := mergeOpenRouter([][]any{cat(`[{"id":"a","name":"A","context_length":null,"architecture":"x"},{"id":"a","context_length":8,"architecture":{"input_modalities":null}}]`)})
	if err != nil || len(m) != 1 || m[0].name != "A" || m[0].ctx != float64(8) || m[0].imageIn || m[0].imageOut {
		t.Fatalf("%v %+v", err, m)
	}
}
