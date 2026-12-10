package capturehost

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSourcesFromHost(t *testing.T) {
	var gotTypes, gotToken string
	reply := `{"sources":[{"id":"screen:1:0","name":"Built-in","display_id":"1"},{"id":7},{"id":"window:12:0","name":3},null]}`
	status := 200
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/sources" {
			http.NotFound(w, r)
			return
		}
		gotTypes, gotToken = r.URL.Query().Get("types"), r.Header.Get(TokenHeader)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(reply))
	}))
	defer srv.Close()
	s := &Service{}
	if got := s.Sources(context.Background(), []string{"screen"}); got != nil {
		t.Fatalf("no host: %v", got)
	}
	s.host = &host{url: srv.URL, token: "0123456789abcdef"}
	got := s.Sources(context.Background(), []string{"screen", "window"})
	if gotTypes != "screen,window" || gotToken != "0123456789abcdef" {
		t.Fatal(gotTypes, gotToken)
	}
	want := []Source{{ID: "screen:1:0", Name: "Built-in", DisplayID: "1"}, {ID: "window:12:0"}}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("%+v", got)
	}
	for _, c := range []struct {
		status int
		body   string
	}{{500, `{"sources":[{"id":"x"}]}`}, {200, `not json`}, {200, `{"sources":{}}`}, {200, `[]`}} {
		status, reply = c.status, c.body
		if got := s.Sources(context.Background(), []string{"window"}); len(got) != 0 {
			t.Fatalf("%d %s: %v", c.status, c.body, got)
		}
	}
}
