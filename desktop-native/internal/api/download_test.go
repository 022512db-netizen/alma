package api

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func downloadFixture(t *testing.T, h http.HandlerFunc) (*Client, string) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return NewClient(srv.URL), filepath.Join(t.TempDir(), "big.bin")
}

// leftOnly fails when the folder holds anything but out (want) or, when
// the download failed, anything at all.
func leftOnly(t *testing.T, out string, want ...string) {
	t.Helper()
	es, _ := os.ReadDir(filepath.Dir(out))
	var names []string
	for _, e := range es {
		names = append(names, e.Name())
	}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Fatalf("the folder holds %v, want %v", names, want)
	}
}

// Over 50 MB comes whole (Discord: GuanM), a connection that breaks midway
// goes on from there, and an older server that ignores Range too.
func TestDownloadFileWhole(t *testing.T) {
	data := bytes.Repeat([]byte("0123456789abcdef"), 4<<20) // 64 MB
	for _, ranges := range []bool{true, false} {
		var asked []string
		c, out := downloadFixture(t, func(w http.ResponseWriter, r *http.Request) {
			asked = append(asked, r.Header.Get("Range"))
			from := 0
			if ranges && r.Header.Get("Range") != "" {
				from, _ = strconv.Atoi(strings.Split(strings.TrimPrefix(r.Header.Get("Range"), "bytes="), "-")[0])
			}
			w.Header().Set("Content-Length", strconv.Itoa(len(data)-from))
			if from > 0 {
				w.WriteHeader(http.StatusPartialContent)
			}
			if len(asked) == 1 { // breaks after 20 MB
				_, _ = w.Write(data[:20<<20])
				panic(http.ErrAbortHandler)
			}
			_, _ = w.Write(data[from:])
		})
		if err := c.DownloadFile(context.Background(), "/api/f", out); err != nil {
			t.Fatal(err)
		}
		got, _ := os.ReadFile(out)
		if !bytes.Equal(got, data) {
			t.Fatalf("ranges %v: got %d of %d bytes", ranges, len(got), len(data))
		}
		if len(asked) != 2 || asked[0] != "" || !strings.HasSuffix(asked[1], "-"+strconv.Itoa(len(data)-1)) {
			t.Fatalf("asked %q", asked)
		}
		leftOnly(t, out, "big.bin")
	}
}

func TestDownloadFileFails(t *testing.T) {
	c, out := downloadFixture(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(404)
		_, _ = w.Write([]byte(`{"error":"File not found"}`))
	})
	var he *Error
	if err := c.DownloadFile(context.Background(), "/api/f", out); !errors.As(err, &he) || he.Status != 404 || he.Message != "File not found" {
		t.Fatalf("err = %v", err)
	}
	leftOnly(t, out)

	// A server that stops sending is given up on, and nothing is left.
	defer func(d time.Duration) { downloadStall = d }(downloadStall)
	downloadStall = 30 * time.Millisecond
	c, out = downloadFixture(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "10")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	})
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if err := c.DownloadFile(ctx, "/api/f", out); err == nil {
		t.Fatal("a download that never came succeeded")
	}
	leftOnly(t, out)
}

// Bytes for a preview are never cut off silently.
func TestArtFetchBytesOverTheLimit(t *testing.T) {
	c, _ := downloadFixture(t, func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("0123456789")) })
	if b, err := c.ArtFetchBytes(context.Background(), "/api/f", 10); err != nil || len(b) != 10 {
		t.Fatalf("at the limit: %q %v", b, err)
	}
	var he *Error
	if b, err := c.ArtFetchBytes(context.Background(), "/api/f", 9); !errors.As(err, &he) || he.Status != 413 || b != nil {
		t.Fatalf("over the limit: %q %v", b, err)
	}
}
