package app

import (
	"bytes"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// After T3Code #38443: an image whose upload failed stays in the
// composer, marked; a send is refused while it is there; a click on it
// uploads again, and it lands as an ordinary attachment.
func TestFailedUploadStaysAndRetries(t *testing.T) {
	var fail atomic.Bool
	fail.Store(true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/attachments/image" {
			if fail.Load() {
				http.Error(w, "boom", http.StatusBadGateway)
				return
			}
			w.Write([]byte(`{"url":"http://x/a.jpg","mediaType":"image/jpeg"}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	a, _ := liveApp()
	a.cmpInit()
	a.client = api.NewClient(srv.URL)
	q := make(chan func(), 64)
	a.post = func(f func()) { q <- f }
	drainUntil := func(what string, ok func() bool) {
		t.Helper()
		deadline := time.After(10 * time.Second)
		for !ok() {
			select {
			case f := <-q:
				f()
			case <-deadline:
				t.Fatalf("timed out: %s", what)
			}
		}
	}
	var pb bytes.Buffer
	png.Encode(&pb, image.NewRGBA(image.Rect(0, 0, 40, 30)))
	key := "t1"
	a.cmpAddImage(key, "shot.png", pb.Bytes(), "image/png", int64(pb.Len()))
	chip := func() *cmpAtt {
		if l := a.cmp.atts[key]; len(l) == 1 {
			return l[0]
		}
		return nil
	}
	drainUntil("the failed chip", func() bool { return chip() != nil && chip().failed })
	if at := chip(); at.uploading || at.retry == nil || at.thumb == nil {
		t.Fatalf("failed chip %+v", at)
	}
	if a.cmpSubmit(key, "look") {
		t.Fatal("a send went past an image that didn't upload")
	}
	if len(a.cmpTakeReadyAtts(key, false)) != 0 {
		t.Fatal("a failed image counts as ready")
	}

	fail.Store(false)
	chip().retry()
	if !chip().uploading || chip().failed {
		t.Fatalf("retry didn't show it uploading: %+v", chip())
	}
	drainUntil("the retried upload", func() bool { return chip() != nil && chip().dataURL == "http://x/a.jpg" })
	if at := chip(); at.failed || at.uploading {
		t.Fatalf("landed chip %+v", at)
	}
}
