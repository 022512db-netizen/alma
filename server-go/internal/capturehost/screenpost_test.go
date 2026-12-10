package capturehost

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestScreenPost(t *testing.T) {
	var gotBody, gotToken, gotType string
	status, reply := 200, `{"state":"on","windows":[3]}`
	slow := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" {
			<-slow
			return
		}
		b, _ := io.ReadAll(r.Body)
		gotBody, gotToken, gotType = string(b), r.Header.Get(TokenHeader), r.Header.Get("Content-Type")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(reply))
	}))
	defer srv.Close()
	defer close(slow)
	s := &Service{}
	ctx := context.Background()
	want := func(err error, msg, code string) {
		t.Helper()
		var se *ScreenError
		if !errors.As(err, &se) || se.Message != msg || se.Code != code {
			t.Fatalf("%#v, want %q %q", err, msg, code)
		}
	}
	_, err := s.ScreenPost(ctx, "/screen/privacy", map[string]any{"on": true}, time.Second)
	want(err, screenOpenApp, "")

	s.host = &host{url: srv.URL, token: "0123456789abcdef"}
	v, err := s.ScreenPost(ctx, "/screen/privacy", map[string]any{"on": true, "ttlMs": 8000}, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if gotBody != `{"on":true,"ttlMs":8000}` || gotToken != "0123456789abcdef" || gotType != "application/json" {
		t.Fatal(gotBody, gotToken, gotType)
	}
	if o, ok := v.(interface{ Val(string) any }); !ok || o.Val("state") != "on" {
		t.Fatalf("%#v", v)
	}
	status, reply = 200, "not json"
	if v, err := s.ScreenPost(ctx, "/x", nil, time.Second); err != nil || v != nil {
		t.Fatal(v, err)
	}
	status, reply = 404, `{"error":"no such route"}`
	_, err = s.ScreenPost(ctx, "/x", nil, time.Second)
	want(err, screenUpdateApp, "")
	status, reply = 423, `{"error":"The Mac is locked","code":"locked"}`
	_, err = s.ScreenPost(ctx, "/x", nil, time.Second)
	want(err, "The Mac is locked", "locked")
	status, reply = 500, `oops`
	_, err = s.ScreenPost(ctx, "/x", nil, time.Second)
	want(err, "The Alma app failed (500)", "")
	_, err = s.ScreenPost(ctx, "/slow", nil, 50*time.Millisecond)
	want(err, screenNoAnswer, "")

	s.host = &host{url: "http://127.0.0.1:1", token: "0123456789abcdef"}
	_, err = s.ScreenPost(ctx, "/x", nil, time.Second)
	want(err, screenOpenApp, "")
}
