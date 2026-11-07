package app

// A loopback file server for the panel's web pages: the bundled pdf.js,
// mammoth and mermaid, the preview pages themselves, and the workspace
// file bytes, proxied from the Alma server with their ranges (so media
// seek and pdf.js fetches same-origin). Every path sits under a random
// token, so other local pages cannot read through it.

import (
	"crypto/rand"
	"crypto/sha1"
	"embed"
	"encoding/hex"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
)

//go:embed ap_assets
var apAssets embed.FS

type apServer struct {
	base   string // http://127.0.0.1:port/<token>
	mu     sync.Mutex
	pages  map[string]string
	client func() *api.Client
}

var (
	apSrvMu sync.Mutex
	apSrv   *apServer
)

func apSrvNow() *apServer {
	apSrvMu.Lock()
	defer apSrvMu.Unlock()
	return apSrv
}

// apServe starts the server on first use; nil when it cannot listen.
func (a *App) apServe() *apServer {
	apSrvMu.Lock()
	defer apSrvMu.Unlock()
	if apSrv != nil {
		return apSrv
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil
	}
	var tok [16]byte
	_, _ = rand.Read(tok[:])
	s := &apServer{base: "http://" + ln.Addr().String() + "/" + hex.EncodeToString(tok[:]), pages: map[string]string{}}
	s.client = func() *api.Client {
		done := make(chan *api.Client, 1)
		a.update(func() { done <- a.client })
		select {
		case c := <-done:
			return c
		case <-time.After(2 * time.Second):
			return nil
		}
	}
	prefix := strings.TrimPrefix(s.base, "http://"+ln.Addr().String())
	mux := http.NewServeMux()
	mux.HandleFunc(prefix+"/a/", s.asset)
	mux.HandleFunc(prefix+"/p/", s.page)
	mux.HandleFunc(prefix+"/f", s.file)
	go func() { _ = http.Serve(ln, mux) }()
	apSrv = s
	return s
}

// pageURL keeps doc and returns where it is served.
func (s *apServer) pageURL(doc string) string {
	h := sha1.Sum([]byte(doc))
	id := hex.EncodeToString(h[:8])
	s.mu.Lock()
	s.pages[id] = doc
	s.mu.Unlock()
	return s.base + "/p/" + id
}

// fileURL is where the page fetches u (an Alma server URL) from.
func (s *apServer) fileURL(u string) string { return s.base + "/f?u=" + url.QueryEscape(u) }

func (s *apServer) asset(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Path[strings.LastIndex(r.URL.Path, "/a/")+3:]
	b, err := apAssets.ReadFile("ap_assets/" + name)
	if err != nil || strings.Contains(name, "/") {
		http.NotFound(w, r)
		return
	}
	ct := "application/octet-stream"
	switch {
	case strings.HasSuffix(name, ".mjs"), strings.HasSuffix(name, ".js"):
		ct = "text/javascript; charset=utf-8"
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "max-age=86400")
	_, _ = w.Write(b)
}

func (s *apServer) page(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
	s.mu.Lock()
	doc, ok := s.pages[id]
	s.mu.Unlock()
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, doc)
}

func (s *apServer) file(w http.ResponseWriter, r *http.Request) {
	u := r.URL.Query().Get("u")
	c := s.client()
	if c == nil || !strings.HasPrefix(u, c.Base+"/") {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, u, nil)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if rg := r.Header.Get("Range"); rg != "" {
		req.Header.Set("Range", rg)
	}
	// Media streams outlive the client's request timeout.
	hc := *c.HTTP
	hc.Timeout = 0
	resp, err := hc.Do(req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	for _, k := range []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges", "Last-Modified", "ETag"} {
		if v := resp.Header.Get(k); v != "" {
			w.Header().Set(k, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}
