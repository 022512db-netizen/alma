package nupdate

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

// A download whose connection goes quiet ends in ErrStalled instead of
// hanging (T3Code #26244); one that keeps sending is not cut off.
func TestDownloadStallGivesUp(t *testing.T) {
	old := StallTimeout
	StallTimeout = 300 * time.Millisecond
	defer func() { StallTimeout = old }()
	release := make(chan struct{})
	defer close(release)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "1000")
		w.Write(make([]byte, 100))
		w.(http.Flusher).Flush()
		if r.URL.Path == "/slow" {
			// Trickles in under the timeout, then completes.
			for range 9 {
				time.Sleep(150 * time.Millisecond)
				w.Write(make([]byte, 100))
				w.(http.Flusher).Flush()
			}
			return
		}
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	u := &Updater{}
	dst := filepath.Join(t.TempDir(), "a.zip")
	start := time.Now()
	err := u.download(context.Background(), &Update{URL: srv.URL + "/dead", File: File{Size: 1000}}, dst, nil)
	if !errors.Is(err, ErrStalled) {
		t.Fatalf("err = %v, want ErrStalled", err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("gave up after %v", d)
	}
	err = u.download(context.Background(), &Update{URL: srv.URL + "/slow", File: File{Size: 1000}}, dst, nil)
	if errors.Is(err, ErrStalled) {
		t.Fatalf("a trickling download was cut off")
	}
}
