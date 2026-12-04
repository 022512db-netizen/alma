package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
)

// A big file goes in chunks, and a chunk whose answer was lost is not
// appended twice: the server's 409 says where to go on from.
func TestCmpUploadFileChunks(t *testing.T) {
	var mu sync.Mutex
	var got []byte
	upload := ""
	dropped := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/api/attachments/chunk":
			b, _ := io.ReadAll(r.Body)
			off, _ := strconv.ParseInt(r.Header.Get("X-Alma-Offset"), 10, 64)
			if upload == "" {
				upload = r.Header.Get("X-Alma-Upload")
			}
			if r.Header.Get("X-Alma-Upload") != upload {
				t.Errorf("upload id changed")
			}
			if off != int64(len(got)) {
				w.WriteHeader(http.StatusConflict)
				_ = json.NewEncoder(w).Encode(map[string]any{"error": "at", "size": len(got)})
				return
			}
			got = append(got, b...)
			if !dropped && len(got) > CmpChunkSize { // the second chunk lands, its answer is lost
				dropped = true
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"size": len(got)})
		case "/api/attachments/chunk/finish":
			var body struct {
				Upload   string `json:"upload"`
				Size     int64  `json:"size"`
				Filename string `json:"filename"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.Upload != upload || body.Size != int64(len(got)) || body.Filename != "big%20file.zip" {
				t.Errorf("finish = %+v (have %d)", body, len(got))
			}
			_ = json.NewEncoder(w).Encode(CmpUploadedFile{FilePath: "/remote/big.zip", Size: body.Size})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	data := make([]byte, 2*CmpChunkSize+123)
	for i := range data {
		data[i] = byte(i % 251)
	}
	var last int64
	up, err := NewClient(srv.URL).CmpUploadFileChunks(t.Context(), bytes.NewReader(data), int64(len(data)), "big file.zip", func(n int64) { last = n })
	if err != nil || up.FilePath != "/remote/big.zip" {
		t.Fatalf("upload: %+v %v", up, err)
	}
	if !bytes.Equal(got, data) || last != int64(len(data)) || !dropped {
		t.Fatalf("server has %d bytes (want %d), progress %d, dropped %v", len(got), len(data), last, dropped)
	}
}

// An older server has no chunk route: the caller hears so.
func TestCmpUploadFileChunksOldServer(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	_, err := NewClient(srv.URL).CmpUploadFileChunks(t.Context(), bytes.NewReader([]byte("x")), 1, "a", nil)
	if err != ErrCmpNoChunks {
		t.Fatalf("err = %v", err)
	}
}
