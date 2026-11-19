package nodebridge

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCompactSummarize(t *testing.T) {
	var answer string
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != CompactSummaryPath || r.Header.Get(SecretHeader) != "s" {
			http.Error(w, "no", 403)
			return
		}
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &got)
		io.WriteString(w, answer)
	}))
	defer srv.Close()
	c := New(func() string { return strings.TrimPrefix(srv.URL, "http://") }, "s")

	answer = `{"text":"## s"}`
	if s, err := c.CompactSummarize(context.Background(), "s1", "I", "P"); err != nil || s != "## s" {
		t.Fatalf("%q %v", s, err)
	}
	if got["id"] != "s1" || got["instructions"] != "I" || got["prompt"] != "P" {
		t.Fatalf("body %v", got)
	}
	answer = `{"text":""}`
	if s, err := c.CompactSummarize(context.Background(), "s1", "I", "P"); err != nil || s != "" {
		t.Fatalf("empty: %q %v", s, err)
	}
	answer = `{"error":{"isError":true,"message":"boom","string":"Error: boom"}}`
	_, err := c.CompactSummarize(context.Background(), "s1", "I", "P")
	se, ok := err.(*SummaryError)
	if !ok || se.Error() != "boom" || se.JSString() != "boom" {
		t.Fatalf("error: %#v", err)
	}
	answer = `{"error":{"isError":false,"message":"","string":"[object Object]"}}`
	_, err = c.CompactSummarize(context.Background(), "s1", "I", "P")
	se, ok = err.(*SummaryError)
	if !ok || se.Error() != "" || se.JSString() != "[object Object]" {
		t.Fatalf("thrown value: %#v", err)
	}
	answer = `[]`
	if _, err := c.CompactSummarize(context.Background(), "s1", "I", "P"); err == nil {
		t.Fatal("bad answer")
	}
}
