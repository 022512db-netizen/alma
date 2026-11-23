package providers

import (
	"context"
	"net/http"
	"reflect"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func parseJSON(t *testing.T, s string) any {
	t.Helper()
	v, err := jsonx.Parse([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// gateway-limits-refresh.test.ts's applyGatewayLimits cases.
func TestApplyGatewayLimits(t *testing.T) {
	stored := parseJSON(t, `[{"id":"a","name":"A","capabilities":{"contextWindow":128000,"maxOutputTokens":8192,"vision":true}},{"id":"b","name":"B"},{"id":"c","name":"C","capabilities":{"contextWindow":1000}}]`).([]any)
	items := parseJSON(t, `[{"id":"a","context_length":262144,"max_completion_tokens":32768},{"id":"b","max_input_tokens":200000,"max_output_tokens":0},{"id":"c","context_window":1000},{"id":"x","context_window":5}]`).([]any)
	got := applyGatewayLimits(stored, items)
	want := `[{"id":"a","name":"A","capabilities":{"contextWindow":262144,"maxOutputTokens":32768,"vision":true}},{"id":"b","name":"B","capabilities":{"contextWindow":200000}},{"id":"c","name":"C","capabilities":{"contextWindow":1000}}]`
	if jsonx.MarshalString(got) != want {
		t.Fatalf("got %s", jsonx.MarshalString(got))
	}
	// Unchanged: nil, so nothing is written.
	if applyGatewayLimits(got, items) != nil {
		t.Fatal("a second apply changed something")
	}
	if applyGatewayLimits(stored, parseJSON(t, `[{"id":"a"},{"id":"b","context_window":-1}]`).([]any)) != nil {
		t.Fatal("limits without positive numbers changed something")
	}
}

func TestGatewayModelsURLs(t *testing.T) {
	for _, c := range []struct {
		typ, base string
		want      []string
	}{
		{"openai", "https://gw.test/v1/", []string{"https://gw.test/v1/models"}},
		{"custom", "https://gw.test/v1", []string{"https://gw.test/v1/models"}},
		{"custom", "https://gw.test/api/v2beta", []string{"https://gw.test/api/v2beta/models"}},
		{"custom", " https://gw.test// ", []string{"https://gw.test/models", "https://gw.test/v1/models"}},
		{"openai", "https://gw.test", []string{"https://gw.test/models"}},
	} {
		if got := gatewayModelsURLs(c.typ, c.base); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s %q: %v, want %v", c.typ, c.base, got, c.want)
		}
	}
}

func TestGatewayLimitsRefresh(t *testing.T) {
	r := newRig(t)
	r.up.handle = func(w http.ResponseWriter, req *http.Request) {
		switch req.URL.Path {
		case "/gw/v1/models":
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"data":[{"id":"m1","context_length":262144,"max_completion_tokens":65536}]}`))
		default:
			w.WriteHeader(404)
		}
	}
	models := `[{"id":"m1","name":"M1","capabilities":{"contextWindow":128000}}]`
	r.insert(t, map[string]any{"id": "gw", "type": "custom", "baseURL": r.url + "/gw", "availableModels": models, "customHeaders": `{"X-Team":"t1"}`, "apiKey": "sk-1"})
	r.insert(t, map[string]any{"id": "off", "type": "custom", "baseURL": r.url + "/gw", "availableModels": models, "enabled": 0})
	r.insert(t, map[string]any{"id": "anth", "type": "custom", "apiFormat": "anthropic", "baseURL": r.url + "/gw", "availableModels": models})
	r.insert(t, map[string]any{"id": "empty", "type": "openai", "baseURL": r.url + "/gw"})
	(&GatewayLimits{Service: r.svc}).Refresh(context.Background())

	reqs := r.up.take()
	var paths []string
	for _, q := range reqs {
		paths = append(paths, q.URL.Path)
		if q.Header.Get("Authorization") != "Bearer sk-1" || q.Header.Get("X-Team") != "t1" {
			t.Errorf("%s headers: %v", q.URL.Path, q.Header)
		}
	}
	// /models 404s, so the custom provider's /v1/models is tried next.
	if want := []string{"/gw/models", "/gw/v1/models"}; !reflect.DeepEqual(paths, want) {
		t.Fatalf("requests %v, want %v", paths, want)
	}
	read := func(id string) string {
		var s string
		if err := r.db.QueryRow(`select available_models from providers where id = ?`, id).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	if got, want := read("gw"), `[{"id":"m1","name":"M1","capabilities":{"contextWindow":262144,"maxOutputTokens":65536}}]`; got != want {
		t.Fatalf("gw models %s, want %s", got, want)
	}
	for _, id := range []string{"off", "anth"} {
		if got := read(id); got != models {
			t.Fatalf("%s changed: %s", id, got)
		}
	}
}
