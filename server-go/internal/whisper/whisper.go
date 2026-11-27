// Package whisper serves the whisper.cpp model routes (B61): server.ts
// getWhisperModels / downloadWhisperModel / performWhisperModelDownload /
// deleteWhisperModel. The models live in <userData>/whisper_models as
// ggml-<id>.bin; a download streams to <file>.tmp through networkFetch and
// is renamed into place. The in-progress downloads (progress, speed, the
// abort handle) are this package's map, shared by the three routes, as
// Node's whisperDownloads is.
package whisper

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/providers"
	"github.com/yetone/alma/server-go/internal/router"
)

// Group is the routes' kill-switch name.
const Group = "whisper"

// modelBases are where the models come from, tried in order (Node's
// WHISPER_MODEL_HOSTS): huggingface.co, then its mirror, which mainland
// China reaches when huggingface.co does not. Tests swap them.
var modelBases = []string{
	"https://huggingface.co/ggerganov/whisper.cpp/resolve/main/",
	"https://hf-mirror.com/ggerganov/whisper.cpp/resolve/main/",
}

// headersTimeout is how long a host may take to answer before the next
// one is tried (WHISPER_HEADERS_TIMEOUT_MS).
var headersTimeout = 20 * time.Second

var validModels = map[string]bool{
	"tiny": true, "tiny.en": true, "base": true, "base.en": true, "small": true, "small.en": true,
	"medium": true, "medium.en": true, "large-v1": true, "large-v2": true, "large-v3": true, "large-v3-turbo": true,
}

// Fetcher is the networkFetch the downloads go through.
type Fetcher interface {
	Preflight(ctx context.Context, plain bool, req providers.StreamRequest) error
	Net(ctx context.Context, req providers.StreamRequest) (*providers.StreamResponse, error)
}

// Service holds the models directory and the downloads in flight.
type Service struct {
	DataDir string
	Fetch   Fetcher
	// Idle (G22) reports a lazy Node child that has not started: Node's
	// constructor makes the models directory, so the list makes it then
	// instead of leaving a missing one to Node. nil: never.
	Idle func() bool
	// now is Date.now (tests).
	now func() time.Time

	mu        sync.Mutex
	downloads map[string]*download
	order     []string // insertion order of downloads (Map iteration)
	// failures is whisperFailures: a download's last error, listed until
	// the model is started again or deleted.
	failures map[string]string
	fOrder   []string
}

// setFailure records (msg != "") or clears id's failure; s.mu is held.
func (s *Service) setFailure(id, msg string) {
	for i, x := range s.fOrder {
		if x == id {
			s.fOrder = append(s.fOrder[:i], s.fOrder[i+1:]...)
			break
		}
	}
	delete(s.failures, id)
	if msg == "" {
		return
	}
	if s.failures == nil {
		s.failures = map[string]string{}
	}
	s.failures[id] = msg
	s.fOrder = append(s.fOrder, id)
}

type download struct {
	progress, downloaded, total, speed float64
	cancel                             context.CancelFunc
}

// Register adds the three routes.
func (s *Service) Register(r *router.Registry) {
	r.Handle(http.MethodGet, "/api/whisper/models", Group, false, s.list)
	r.Handle(http.MethodPost, "/api/whisper/models/:modelId/download", Group, false, s.startDownload)
	r.Handle(http.MethodDelete, "/api/whisper/models/:modelId", Group, false, s.delete)
}

func (s *Service) dir() string { return filepath.Join(s.DataDir, "whisper_models") }

func (s *Service) modelPath(id string) string { return filepath.Join(s.dir(), "ggml-"+id+".bin") }

func (s *Service) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

// safeSegment is isSafePathSegment; with it, ggml-<id>.bin is one name in
// the directory, so isPathWithin holds too.
func safeSegment(id string) bool {
	return id != "" && id != "." && id != ".." && !strings.ContainsAny(id, "/\\\x00")
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

func (s *Service) list(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	entries, err := os.ReadDir(s.dir())
	if errors.Is(err, fs.ErrNotExist) && s.Idle != nil && s.Idle() {
		if os.MkdirAll(s.dir(), 0o755) == nil { // G22: fs.mkdirSync(whisperModelsDir, {recursive})
			entries, err = os.ReadDir(s.dir())
		}
	}
	if err != nil {
		return httpx.ErrDefer // the 500 carries Node's fs error text
	}
	downloaded := []any{}
	for _, e := range entries {
		f := e.Name()
		if strings.HasPrefix(f, "ggml-") && strings.HasSuffix(f, ".bin") {
			// .replace('ggml-','').replace('.bin',''): the first of each.
			id := strings.Replace(strings.Replace(f, "ggml-", "", 1), ".bin", "", 1)
			downloaded = append(downloaded, id)
		}
	}
	downloading := jsonx.NewObject()
	s.mu.Lock()
	for _, id := range s.order {
		d := s.downloads[id]
		eta := 0.0
		if d.speed > 0 {
			eta = (d.total - d.downloaded) / d.speed
		}
		o := jsonx.NewObject()
		o.Set("progress", d.progress)
		o.Set("downloadedBytes", d.downloaded)
		o.Set("totalBytes", d.total)
		o.Set("speed", d.speed)
		o.Set("eta", eta)
		downloading.Set(id, o)
	}
	failed := jsonx.NewObject()
	for _, id := range s.fOrder {
		failed.Set(id, s.failures[id])
	}
	s.mu.Unlock()
	out := jsonx.NewObject()
	out.Set("downloadedModels", downloaded)
	out.Set("downloadingModels", downloading)
	out.Set("failedModels", failed)
	out.Set("modelsDir", s.dir())
	httpx.JSON(w, r, http.StatusOK, out)
	return nil
}

func (s *Service) startDownload(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	id := router.Param(r, "modelId")
	if !validModels[id] {
		httpx.Error(w, r, http.StatusBadRequest, "Invalid model ID: "+id)
		return nil
	}
	path := s.modelPath(id)
	reply := func(msg string, withPath bool) error {
		o := jsonx.NewObject()
		o.Set("success", true)
		o.Set("message", msg)
		if withPath {
			o.Set("modelPath", path)
		}
		httpx.JSON(w, r, http.StatusOK, o)
		return nil
	}
	if exists(path) {
		return reply("Model already downloaded", true)
	}
	req := modelRequest(modelBases[0], id)
	s.mu.Lock()
	if _, busy := s.downloads[id]; busy {
		s.mu.Unlock()
		return reply("Download already in progress", false)
	}
	if err := s.Fetch.Preflight(r.Context(), false, req); providers.Unported(err) {
		s.mu.Unlock()
		return httpx.ErrDefer // Node sends it (and then owns its progress)
	}
	ctx, cancel := context.WithCancel(context.Background())
	d := &download{cancel: cancel}
	if s.downloads == nil {
		s.downloads = map[string]*download{}
	}
	s.downloads[id] = d
	s.order = append(s.order, id)
	s.setFailure(id, "")
	s.mu.Unlock()
	go func() {
		defer cancel()
		s.perform(ctx, id, d, path)
	}()
	return reply("Download started", false)
}

// forget drops id's entry when it is still d (a later download of the
// same id keeps its own).
func (s *Service) forget(id string, d *download) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.downloads[id] != d {
		return
	}
	delete(s.downloads, id)
	for i, x := range s.order {
		if x == id {
			s.order = append(s.order[:i], s.order[i+1:]...)
			break
		}
	}
}

func modelRequest(base, id string) providers.StreamRequest {
	return providers.StreamRequest{Method: http.MethodGet, URL: base + "ggml-" + id + ".bin",
		Headers: [][2]string{{"user-agent", "Alma-Desktop-App"}}}
}

// fetch is fetchWhisperModel: the first host that answers 2xx. One that
// fails, says no, or sends no headers within headersTimeout gives way to
// the next; the body stays under ctx.
func (s *Service) fetch(ctx context.Context, id string) (*providers.StreamResponse, error) {
	var last error
	for _, base := range modelBases {
		if ctx.Err() != nil {
			break
		}
		actx, acancel := context.WithCancel(ctx)
		var timedOut atomic.Bool
		timer := time.AfterFunc(headersTimeout, func() { timedOut.Store(true); acancel() })
		res, err := s.Fetch.Net(actx, modelRequest(base, id))
		timer.Stop()
		switch {
		case err != nil:
			last = err
			if timedOut.Load() && ctx.Err() == nil {
				last = errors.New(hostOf(base) + " did not answer")
			}
		case !res.OK():
			last = errors.New("HTTP " + strconv.Itoa(res.Status) + ": " + res.StatusText)
			res.Body.Close()
		default:
			context.AfterFunc(ctx, acancel) // the body lives as long as the download
			return res, nil
		}
		acancel()
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return nil, last
}

func hostOf(base string) string {
	h := strings.TrimPrefix(strings.TrimPrefix(base, "https://"), "http://")
	if i := strings.IndexByte(h, '/'); i >= 0 {
		h = h[:i]
	}
	return h
}

func (s *Service) perform(ctx context.Context, id string, d *download, dest string) {
	tmp := dest + ".tmp"
	defer s.forget(id, d)
	err := func() error {
		res, err := s.fetch(ctx, id)
		if err != nil {
			return err
		}
		defer res.Body.Close()
		total := 0.0
		if cl := res.Header.Get("Content-Length"); cl != "" {
			if n, err := strconv.ParseInt(strings.TrimSpace(cl), 10, 64); err == nil {
				total = float64(n)
			}
		}
		s.mu.Lock()
		d.total = total
		s.mu.Unlock()
		f, err := os.Create(tmp)
		if err != nil {
			return err
		}
		defer f.Close()
		buf := make([]byte, 64<<10)
		got := 0.0
		lastT, lastB := s.clock(), 0.0
		for {
			n, rerr := res.Body.Read(buf)
			if n > 0 {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				if _, err := f.Write(buf[:n]); err != nil {
					return err
				}
				got += float64(n)
				s.mu.Lock()
				d.downloaded = got
				if total > 0 {
					d.progress = got / total * 100
				}
				now := s.clock()
				if dt := float64(now.Sub(lastT).Milliseconds()); dt >= 500 {
					d.speed = (got - lastB) / dt * 1000
					lastT, lastB = now, got
				}
				s.mu.Unlock()
			}
			if rerr == io.EOF {
				break
			}
			if rerr != nil {
				return rerr
			}
		}
		if err := f.Close(); err != nil {
			return err
		}
		return os.Rename(tmp, dest)
	}()
	if err != nil {
		os.Remove(tmp)
		// A failure the user did not ask for (not a delete's cancel) is
		// listed: without it the row just went back to Download, which read
		// as a click that did nothing.
		if ctx.Err() == nil {
			s.mu.Lock()
			if s.downloads[id] == d {
				s.setFailure(id, err.Error())
			}
			s.mu.Unlock()
		}
	}
}

func (s *Service) delete(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	id := router.Param(r, "modelId")
	if !safeSegment(id) {
		httpx.Error(w, r, http.StatusBadRequest, "Invalid model ID: "+id)
		return nil
	}
	s.mu.Lock()
	s.setFailure(id, "")
	if d := s.downloads[id]; d != nil {
		d.cancel()
		s.mu.Unlock()
		s.forget(id, d)
	} else {
		s.mu.Unlock()
	}
	path := s.modelPath(id)
	st, err := os.Stat(path)
	if err != nil {
		httpx.Error(w, r, http.StatusNotFound, "Model not found")
		return nil
	}
	// unlinkSync never takes a directory (os.Remove would, when empty).
	if st.IsDir() {
		return httpx.ErrDefer
	}
	if err := os.Remove(path); err != nil {
		return httpx.ErrDefer // Node's unlinkSync error text (the abort above is the same)
	}
	o := jsonx.NewObject()
	o.Set("success", true)
	o.Set("message", "Model deleted")
	httpx.JSON(w, r, http.StatusOK, o)
	return nil
}
