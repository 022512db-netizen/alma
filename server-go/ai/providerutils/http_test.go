package providerutils

import (
	"context"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

// TestCombineHeadersCaseInsensitive pins combineHeaders + normalizeHeaders:
// a later map's name replaces an earlier one whatever the letter case.
func TestCombineHeadersCaseInsensitive(t *testing.T) {
	got := NormalizeHeaders(CombineHeaders(
		map[string]string{"Content-Type": "application/json", "authorization": "Bearer sdk"},
		map[string]string{"content-type": "text/plain", "X-Custom": "a"},
		map[string]string{"AUTHORIZATION": "Bearer user", "x-custom": "b"},
		nil,
	))
	want := map[string]string{"content-type": "text/plain", "authorization": "Bearer user", "x-custom": "b"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
	// Lowercase earlier, mixed-case later: the later value wins (the old
	// sorted-key normalization let the lowercase one win).
	got = NormalizeHeaders(CombineHeaders(map[string]string{"x-goog-api-key": "sdk"}, map[string]string{"X-Goog-Api-Key": "user"}))
	if got["x-goog-api-key"] != "user" || len(got) != 1 {
		t.Fatalf("got %v", got)
	}
}

func TestPostJSONHeaderOverride(t *testing.T) {
	var seen http.Header
	fetch := func(r *http.Request) (*http.Response, error) {
		seen = r.Header.Clone()
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("{}"))}, nil
	}
	resp, _, err := PostJSON(context.Background(), PostJSONOptions{
		URL: "http://x/y", Body: map[string]any{"a": 1}, Fetch: fetch,
		Headers: map[string]string{"CONTENT-TYPE": "application/vnd+json", "User-Agent": "mine"},
	})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if got := seen.Values("Content-Type"); len(got) != 1 || got[0] != "application/vnd+json" {
		t.Fatalf("content-type %v", got)
	}
	if ua := seen.Get("User-Agent"); !strings.HasPrefix(ua, "mine ai-sdk/provider-utils/") {
		t.Fatalf("user-agent %q", ua)
	}
}
