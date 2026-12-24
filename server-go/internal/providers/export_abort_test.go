package providers

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// A long poll ends when its owner stops it; NetRequest goes on without its
// caller (postmortem 466: every quit with a Telegram bot took the whole 3 s).
func TestNetRequestAbortableEndsWithItsContext(t *testing.T) {
	gone := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
			close(gone)
		case <-time.After(5 * time.Second):
		}
	}))
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)
	at := time.Now()
	_, err := NetRequestAbortable(ctx, nil, nil, "GET", srv.URL, nil, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err %v", err)
	}
	if d := time.Since(at); d > 2*time.Second {
		t.Fatalf("ended after %v", d)
	}
	select {
	case <-gone:
	case <-time.After(2 * time.Second):
		t.Fatal("the request is still open")
	}
}
