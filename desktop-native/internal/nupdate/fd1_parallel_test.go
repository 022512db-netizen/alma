package nupdate

import (
	"bytes"
	"context"
	"crypto/sha512"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func pdSmall(t *testing.T) {
	t.Helper()
	seg, min, stall, back := pdSegment, pdMinSize, pdSegStall, pdBackoff
	pdSegment, pdMinSize, pdSegStall, pdBackoff = 256<<10, 1<<20, 300*time.Millisecond, 10*time.Millisecond
	t.Cleanup(func() { pdSegment, pdMinSize, pdSegStall, pdBackoff = seg, min, stall, back })
}

// pdServer serves one file with Range support; the first `breaks` ranged
// answers stop halfway, the first `quiet` go silent halfway.
type pdServer struct {
	srv           *httptest.Server
	data          []byte
	breaks, quiet atomic.Int64
	noRange       bool
	inFlight      atomic.Int64
	peak          atomic.Int64
	requests      atomic.Int64
}

func newPDServer(t *testing.T, data []byte) *pdServer {
	s := &pdServer{data: data}
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.requests.Add(1)
		n := s.inFlight.Add(1)
		defer s.inFlight.Add(-1)
		for {
			p := s.peak.Load()
			if n <= p || s.peak.CompareAndSwap(p, n) {
				break
			}
		}
		time.Sleep(5 * time.Millisecond) // let the others overlap
		if s.noRange {
			r.Header.Del("Range")
		}
		var cut func()
		if r.Header.Get("Range") != "" {
			if s.breaks.Add(-1) >= 0 {
				cut = func() { panic(http.ErrAbortHandler) }
			} else if s.quiet.Add(-1) >= 0 {
				cut = func() { <-r.Context().Done() }
			}
		}
		if cut != nil {
			w = &pdHalf{ResponseWriter: w, cut: cut}
		}
		http.ServeContent(w, r, "a.zip", time.Time{}, bytes.NewReader(s.data))
	}))
	t.Cleanup(s.srv.Close)
	return s
}

// pdHalf sends the first half of the body, then cuts.
type pdHalf struct {
	http.ResponseWriter
	cut  func()
	sent int
}

func (h *pdHalf) Write(b []byte) (int, error) {
	if h.sent == 0 && len(b) > 1 {
		half := len(b) / 2
		h.ResponseWriter.Write(b[:half])
		h.ResponseWriter.(http.Flusher).Flush()
		h.sent = half
		h.cut()
		return half, http.ErrAbortHandler
	}
	return h.ResponseWriter.Write(b)
}

func pdUpdate(s *pdServer) *Update {
	sum := sha512.Sum512(s.data)
	return &Update{URL: s.srv.URL + "/a.zip", File: File{URL: "a.zip", Size: int64(len(s.data)), SHA512: base64.StdEncoding.EncodeToString(sum[:])}}
}

// A big download goes over several connections at once, and pieces whose
// connection breaks or goes quiet are asked for again from where they got
// to: the file lands whole, with no full restart.
func TestPDParallelDownloadSurvivesBreaks(t *testing.T) {
	pdSmall(t)
	data := c3Random(7, 3<<20)
	s := newPDServer(t, data)
	s.breaks.Store(3)
	s.quiet.Store(1)
	u := &Updater{}
	dst := filepath.Join(t.TempDir(), "a.zip")
	var last, total int64
	must(t, u.download(context.Background(), pdUpdate(s), dst, func(d, n int64) { last, total = d, n }))
	got, _ := os.ReadFile(dst)
	if !bytes.Equal(got, data) {
		t.Fatal("downloaded file differs")
	}
	if last != total || total != int64(len(data)) {
		t.Fatalf("progress %d/%d", last, total)
	}
	if p := s.peak.Load(); p < 2 {
		t.Fatalf("at most %d connection at once", p)
	}
	// 12 pieces, 4 of them asked for twice; a restart would be ~twice that.
	if r := s.requests.Load(); r > 12+4+2 {
		t.Fatalf("%d requests", r)
	}
}

// A server that ignores Range still gets the file, in one stream.
func TestPDNoRangesStreams(t *testing.T) {
	pdSmall(t)
	data := c3Random(8, 2<<20)
	s := newPDServer(t, data)
	s.noRange = true
	dst := filepath.Join(t.TempDir(), "a.zip")
	must(t, (&Updater{}).download(context.Background(), pdUpdate(s), dst, nil))
	if got, _ := os.ReadFile(dst); !bytes.Equal(got, data) {
		t.Fatal("downloaded file differs")
	}
}

// Pieces that assemble into the wrong bytes fail the sha512 check.
func TestPDChecksSHA512(t *testing.T) {
	pdSmall(t)
	data := c3Random(9, 2<<20)
	s := newPDServer(t, data)
	up := pdUpdate(s)
	s.data = append([]byte{}, data...)
	s.data[len(data)-1] ^= 1
	err := (&Updater{}).download(context.Background(), up, filepath.Join(t.TempDir(), "a.zip"), nil)
	if err == nil || !strings.Contains(err.Error(), "sha512") {
		t.Fatalf("err = %v", err)
	}
}
