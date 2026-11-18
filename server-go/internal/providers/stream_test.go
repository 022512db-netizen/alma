package providers

import (
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestStreamerBareSendsAndDecodes(t *testing.T) {
	var gotHdr http.Header
	var gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHdr = r.Header.Clone()
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.Header().Set("Content-Encoding", "gzip")
		w.WriteHeader(201)
		zw := gzip.NewWriter(w)
		_, _ = zw.Write([]byte("hello stream"))
		_ = zw.Close()
	}))
	defer srv.Close()
	s := &Streamer{}
	res, err := s.Bare(context.Background(), StreamRequest{URL: srv.URL + "/v1/chat/completions",
		Headers: [][2]string{{"Authorization", "Bearer k"}, {"x-stainless-retry-count", "0"}}, Body: []byte(`{"a":1}`)})
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil || string(b) != "hello stream" || res.Status != 201 || !res.OK() {
		t.Fatalf("status %d body %q err %v", res.Status, b, err)
	}
	if gotBody != `{"a":1}` || gotHdr.Get("Authorization") != "Bearer k" || gotHdr.Get("X-Stainless-Retry-Count") != "0" {
		t.Fatalf("upstream saw %v %q", gotHdr, gotBody)
	}
	if ct := gotHdr.Get("Content-Type"); ct != "text/plain;charset=UTF-8" {
		t.Fatalf("default content-type %q", ct)
	}
}

func TestStreamerBodyErrors(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "100")
		w.WriteHeader(200)
		_, _ = w.Write([]byte("part"))
		w.(http.Flusher).Flush()
		if r.URL.Path == "/cut" {
			conn, _, _ := w.(http.Hijacker).Hijack()
			conn.Close()
			return
		}
		<-release
	}))
	defer srv.Close()
	defer close(release)
	s := &Streamer{}

	res, err := s.Bare(context.Background(), StreamRequest{URL: srv.URL + "/cut"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = io.ReadAll(res.Body)
	res.Body.Close()
	if !errors.Is(err, ErrTerminated) {
		t.Fatalf("cut body: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	res, err = s.Bare(ctx, StreamRequest{URL: srv.URL + "/hang"})
	if err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(50*time.Millisecond, cancel)
	_, err = io.ReadAll(res.Body)
	res.Body.Close()
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("aborted body: %v", err)
	}
}

func TestStreamerNetRetries(t *testing.T) {
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) < 3 {
			w.WriteHeader(503)
			return
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()
	var waits []time.Duration
	s := &Streamer{sleep: func(_ context.Context, d time.Duration) { waits = append(waits, d) }}
	res, err := s.Net(context.Background(), StreamRequest{URL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.Status != 200 || n.Load() != 3 || len(waits) != 2 || waits[0] != 250*time.Millisecond || waits[1] != 500*time.Millisecond {
		t.Fatalf("status %d attempts %d waits %v", res.Status, n.Load(), waits)
	}
}

func TestStreamerFailures(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()
	s := &Streamer{sleep: func(context.Context, time.Duration) {}}
	_, err := s.Bare(context.Background(), StreamRequest{URL: url})
	if msg, ok := FetchFailure(err); !ok || msg != "fetch failed" {
		t.Fatalf("bare: %v", err)
	}
	_, err = s.Net(context.Background(), StreamRequest{URL: url})
	if msg, ok := FetchFailure(err); !ok || msg != "fetch failed" {
		t.Fatalf("net: %v", err)
	}
	for _, u := range []string{"ftp://x/y", "http://user@x/", "http:/x", "http://x/a b"} {
		if err := s.Preflight(context.Background(), true, StreamRequest{URL: u}); !Unported(err) {
			t.Errorf("%s: %v", u, err)
		}
	}
	if err := s.Preflight(context.Background(), false, StreamRequest{URL: "https://api.example.com/v1/responses"}); err != nil {
		t.Fatalf("preflight: %v", err)
	}
	if !strings.Contains(ErrTerminated.Error(), "terminated") {
		t.Fatal(ErrTerminated)
	}
}

func TestStreamerNodeLogsRequests(t *testing.T) {
	req := StreamRequest{URL: "https://api.example.com/v1/images"}
	on := &Streamer{DB: llmDB(t, `{"requestLog":true}`), NodeLogsRequests: true}
	if err := on.Preflight(context.Background(), false, req); !Unported(err) {
		t.Fatalf("requestLog on: %v", err)
	}
	if err := on.Preflight(context.Background(), true, req); err != nil {
		t.Fatalf("bare fetch logs nothing: %v", err)
	}
	off := &Streamer{DB: llmDB(t, `{"requestLog":false}`), NodeLogsRequests: true}
	if err := off.Preflight(context.Background(), false, req); err != nil {
		t.Fatalf("requestLog off: %v", err)
	}
	other := &Streamer{DB: llmDB(t, `{"requestLog":true}`)}
	if err := other.Preflight(context.Background(), false, req); err != nil {
		t.Fatalf("without NodeLogsRequests: %v", err)
	}
}
