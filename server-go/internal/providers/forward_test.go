package providers

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestNetForwardRetriesAndCancel(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := hits.Add(1)
		b, _ := io.ReadAll(r.Body)
		if r.URL.Path == "/hang" {
			<-r.Context().Done()
			return
		}
		if n == 1 {
			w.WriteHeader(502)
			return
		}
		w.Header().Set("X-Body", string(b)+"|"+r.Header.Get("Content-Type"))
		io.WriteString(w, `{"ok":true}`)
	}))
	defer srv.Close()
	db := llmDB(t, `{"retryAttempts":1}`)
	res, err := NetForward(context.Background(), db, "POST", srv.URL+"/x", []Header{{Name: "Content-Type", Value: "application/json"}}, []byte(`{"a":1}`))
	if err != nil || res.Status != 200 || string(res.Body) != `{"ok":true}` || res.Header.Get("X-Body") != `{"a":1}|application/json` || hits.Load() != 2 {
		t.Fatal(res, err, hits.Load())
	}

	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(50 * time.Millisecond); cancel() }()
	start := time.Now()
	_, err = NetForward(ctx, db, "POST", srv.URL+"/hang", nil, nil)
	if !errors.Is(err, context.Canceled) || time.Since(start) > 5*time.Second {
		t.Fatal(err)
	}

	_, err = NetForward(context.Background(), llmDB(t, `{"proxy":{"enabled":true,"type":"system"}}`), "GET", "https://api.telegram.invalid/x", nil, nil)
	if !errors.Is(err, ErrUnportedFetch) {
		t.Fatalf("system proxy: %v", err)
	}
}

func TestBareFetch(t *testing.T) {
	var ct, body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		ct, body = r.Header.Get("Content-Type"), string(b)
		w.WriteHeader(502) // a bare fetch never retries
	}))
	db := llmDB(t, `{}`)
	res, err := BareFetch(context.Background(), db, "POST", srv.URL+"/x", nil, []byte("hi"))
	if err != nil || res.Status != 502 || ct != "text/plain;charset=UTF-8" || body != "hi" {
		t.Fatal(res, err, ct, body)
	}
	srv.Close()
	_, err = BareFetch(context.Background(), db, "GET", srv.URL+"/x", nil, nil)
	if err == nil || err.Error() != "fetch failed" || !IsFetchError(err) {
		t.Fatal(err)
	}
}
