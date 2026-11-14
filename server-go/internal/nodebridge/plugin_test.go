package nodebridge

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPluginFetchRoundTrip(t *testing.T) {
	var gotMeta map[string]any
	var gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/__alma_go/plugin-fetch" || r.Header.Get(SecretHeader) != "s" {
			t.Errorf("path %s secret %q", r.URL.Path, r.Header.Get(SecretHeader))
		}
		raw, _ := base64.StdEncoding.DecodeString(r.Header.Get("X-Alma-Fetch"))
		_ = json.Unmarshal(raw, &gotMeta)
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		hs, _ := json.Marshal([][2]string{{"content-type", "text/event-stream"}, {"x-a", "1"}, {"x-a", "2"}})
		w.Header().Set("X-Alma-Status", "201")
		w.Header().Set("X-Alma-Status-Text", "Created")
		w.Header().Set("X-Alma-Headers", base64.StdEncoding.EncodeToString(hs))
		_, _ = io.WriteString(w, "data: {}\n\n")
	}))
	defer srv.Close()
	c := New(func() string { return strings.TrimPrefix(srv.URL, "http://") }, "s")
	req, _ := http.NewRequest(http.MethodPost, "https://api.example/v1/responses?x=1", strings.NewReader(`{"model":"m"}`))
	req.Header.Set("Authorization", "Bearer k")
	resp, err := c.PluginFetch("t1")(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 201 || resp.Header.Get("Content-Type") != "text/event-stream" || len(resp.Header.Values("X-A")) != 2 || string(body) != "data: {}\n\n" {
		t.Fatalf("resp %d %v %q", resp.StatusCode, resp.Header, body)
	}
	if gotMeta["threadId"] != "t1" || gotMeta["url"] != "https://api.example/v1/responses?x=1" || gotMeta["method"] != "POST" || gotMeta["body"] != true {
		t.Fatalf("meta %v", gotMeta)
	}
	if h, _ := gotMeta["headers"].(map[string]any); h["Authorization"] != "Bearer k" {
		t.Fatalf("headers %v", gotMeta["headers"])
	}
	if gotBody != `{"model":"m"}` {
		t.Fatalf("body %q", gotBody)
	}
}

func TestPluginFetchErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := base64.StdEncoding.DecodeString(r.Header.Get("X-Alma-Fetch"))
		var m map[string]any
		_ = json.Unmarshal(raw, &m)
		if m["threadId"] == "gone" {
			w.WriteHeader(404)
			_, _ = io.WriteString(w, `{"error":"no plugin fetch for thread gone"}`)
			return
		}
		w.WriteHeader(502)
		_, _ = io.WriteString(w, `{"error":"token refresh failed"}`)
	}))
	defer srv.Close()
	c := New(func() string { return strings.TrimPrefix(srv.URL, "http://") }, "s")
	req, _ := http.NewRequest(http.MethodGet, "https://api.example/models", nil)
	if _, err := c.PluginFetch("t1")(req); err == nil || err.Error() != "token refresh failed" {
		t.Fatalf("502: %v", err)
	}
	req, _ = http.NewRequest(http.MethodGet, "https://api.example/models", nil)
	if _, err := c.PluginFetch("gone")(req); err == nil || !strings.Contains(err.Error(), "no plugin fetch") {
		t.Fatalf("404: %v", err)
	}
	if _, err := New(func() string { return "" }, "s").PluginFetch("t1")(req); err == nil {
		t.Fatal("no Node address must fail")
	}
}
