package localembed

// G461: a model Go runs (GoModels) that is not downloaded yet is fetched
// here while the Node child holds nothing, instead of waking Node for
// transformers.js to fetch it. The files are the ones its
// feature-extraction pipeline at dtype q8 fetches, from
// env.remoteHost + "{model}/resolve/main/" into <cacheDir>/<hfId>/ (the
// layout it reads back), through networkFetch (the proxy and CA
// settings, as embedding.worker.ts's useNetwork). The download state is
// localEmbeddingService's downloadProgress, broadcast as
// local-embedding-progress and answered by GET
// /api/local-embeddings/progress while it is Go's.
//
// Known differences: transformers.js fetches the files together and says
// "loading" as each one ends; Go fetches them one at a time, smallest
// first, and says "loading" once all are on disk. Each file is written to
// a temporary name and renamed, so a broken download leaves no partial
// file behind, and a body that sends nothing for stallTimeout is dropped.
// Kill switches: ALMA_NODE_GEN_LAZY_EMBED_DOWNLOAD=1 (the server's), and
// ALMA_NODE_LOCAL_EMBED=1.

import (
	"context"
	"errors"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/providers"
)

// Fetcher is the networkFetch a download goes through (providers.Streamer).
type Fetcher interface {
	Preflight(ctx context.Context, plain bool, req providers.StreamRequest) error
	Net(ctx context.Context, req providers.StreamRequest) (*providers.StreamResponse, error)
}

// modelHost is transformers.js's env.remoteHost. Tests swap it.
var modelHost = "https://huggingface.co/"

// modelFiles are what the pipeline fetches for a GoModels model at q8,
// smallest first: the model file, whose presence says "downloaded" to
// Runs and get, comes last.
var modelFiles = []string{"config.json", "tokenizer_config.json", "tokenizer.json", embedrunModelFile}

// embedrunModelFile is embedrun.ModelFile with forward slashes (a URL path).
const embedrunModelFile = "onnx/model_quantized.onnx"

// stallTimeout drops a download whose body sends nothing for this long.
var stallTimeout = 60 * time.Second

var errStalled = errors.New("the model download stalled")

// broadcastEvery spaces the "downloading" broadcasts; a change of status
// is always sent.
const broadcastEvery = 250 * time.Millisecond

// modelURL is the file's URL (remotePathTemplate "{model}/resolve/{revision}/").
func modelURL(hfID, file string) string {
	return modelHost + hfID + "/resolve/main/" + file
}

// progressState is DownloadProgress; nil pointers are undefined (left out).
type progressState struct {
	status   string
	modelID  *string // nil: null
	progress float64
	err      *string
	file     *string
	loaded   *float64
	total    *float64
	speed    *float64
}

// object is the state as JSON.stringify writes {...prev, ...update}: the
// keys in the order Node's updates first add them.
func (p *progressState) object() *jsonx.Object {
	o := jsonx.NewObject()
	o.Set("status", p.status)
	if p.modelID != nil {
		o.Set("modelId", *p.modelID)
	} else {
		o.Set("modelId", nil)
	}
	o.Set("progress", p.progress)
	if p.err != nil {
		o.Set("error", *p.err)
	}
	if p.file != nil {
		o.Set("file", *p.file)
	}
	if p.loaded != nil {
		o.Set("loadedBytes", *p.loaded)
	}
	if p.total != nil {
		o.Set("totalBytes", *p.total)
	}
	if p.speed != nil {
		o.Set("speed", *p.speed)
	}
	return o
}

// modelDownload is one download in flight (loadingPromises).
type modelDownload struct {
	done   chan struct{}
	err    error
	cancel context.CancelFunc
}

func ptr[T any](v T) *T { return &v }

// downloadable says whether hfID, not on disk, is Go's to fetch now.
func (r *Runner) downloadable() bool {
	return r.Fetch != nil && r.NodeIdle != nil && r.NodeIdle() && os.Getenv("ALMA_NODE_LOCAL_EMBED") != "1"
}

func (r *Runner) hasModelFile(hfID string) bool {
	st, err := os.Stat(filepath.Join(r.CacheDir, filepath.FromSlash(hfID), embedrunModelFileOS()))
	return err == nil && st.Mode().IsRegular()
}

func embedrunModelFileOS() string { return filepath.FromSlash(embedrunModelFile) }

// ensureDownloaded fetches and loads hfID when it is not on disk and Go
// may, waiting for it under ctx (the load goes on without the caller). An
// error that is not ErrNode is the download's failure, as loadModel
// throws it.
func (r *Runner) ensureDownloaded(ctx context.Context, hfID string) error {
	if r.hasModelFile(hfID) {
		return nil
	}
	d, err := r.startLoad(hfID)
	if err != nil {
		return err
	}
	select {
	case <-d.done:
		return d.err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// startLoad joins hfID's load in flight or starts one: _doLoadModel, the
// files fetched that are not on disk, then the model loaded.
func (r *Runner) startLoad(hfID string) (*modelDownload, error) {
	r.mu.Lock()
	if d := r.dls[hfID]; d != nil {
		r.mu.Unlock()
		return d, nil
	}
	r.mu.Unlock()
	if !r.downloadable() {
		return nil, nodeWhy("local model not downloaded") // Node downloads it
	}
	if err := r.Fetch.Preflight(context.Background(), false, providers.StreamRequest{Method: http.MethodGet, URL: modelURL(hfID, modelFiles[0])}); err != nil {
		return nil, nodeWhy("local model download not Go's")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if d := r.dls[hfID]; d != nil {
		return d, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	d := &modelDownload{done: make(chan struct{}), cancel: cancel}
	if r.dls == nil {
		r.dls = map[string]*modelDownload{}
	}
	r.dls[hfID] = d
	r.prog.status, r.prog.modelID, r.prog.progress, r.prog.err = "downloading", ptr(hfID), 0, nil
	r.sendLocked(true)
	go func() {
		defer cancel()
		err := r.fetchModel(ctx, hfID)
		if err == nil {
			r.mu.Lock()
			r.prog.status, r.prog.progress, r.prog.speed = "loading", 100, nil
			r.sendLocked(true)
			r.mu.Unlock()
			_, err = r.get(hfID)
		}
		r.mu.Lock()
		if r.dls[hfID] == d {
			delete(r.dls, hfID)
		}
		switch {
		case err != nil && ctx.Err() != nil:
			// Release dropped it (the model is being deleted): idle.
			r.prog.status, r.prog.modelID, r.prog.progress = "idle", nil, 0
		case err != nil:
			r.prog.status, r.prog.err = "error", ptr(err.Error())
		default:
			r.prog.status, r.prog.modelID, r.prog.progress = "ready", ptr(hfID), 100
		}
		r.sendLocked(true)
		d.err = err
		r.mu.Unlock()
		if err != nil {
			r.logf("[LocalEmbedding] Failed to load model %s: %v", hfID, err)
		}
		close(d.done)
	}()
	return d, nil
}

// fetchModel writes hfID's files, skipping those on disk (a cache hit).
func (r *Runner) fetchModel(ctx context.Context, hfID string) error {
	dir := filepath.Join(r.CacheDir, filepath.FromSlash(hfID))
	var loadedSum, totalSum float64 // the files seen so far
	lastT, lastB := r.now(), 0.0
	speed := 0.0
	for _, file := range modelFiles {
		dest := filepath.Join(dir, filepath.FromSlash(file))
		if st, err := os.Stat(dest); err == nil && st.Mode().IsRegular() {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		url := modelURL(hfID, file)
		// A body that sends nothing for stallTimeout is dropped.
		fctx, fcancel := context.WithCancel(ctx)
		var stalled atomic.Bool
		stall := time.AfterFunc(stallTimeout, func() { stalled.Store(true); fcancel() })
		stop := func() { stall.Stop(); fcancel() }
		res, err := r.Fetch.Net(fctx, providers.StreamRequest{Method: http.MethodGet, URL: url})
		if err != nil {
			stop()
			if stalled.Load() && ctx.Err() == nil {
				return errStalled
			}
			return err
		}
		if !res.OK() {
			res.Body.Close()
			stop()
			return fileError(res.Status, url)
		}
		total := 0.0
		if n, err := strconv.ParseInt(res.Header.Get("Content-Length"), 10, 64); err == nil && n > 0 {
			total = float64(n)
		}
		base := loadedSum
		totalSum += total
		got := 0.0
		err = writeAtomic(dest, res.Body, func(n int) {
			stall.Reset(stallTimeout)
			got += float64(n)
			now := r.now()
			sum := base + got
			if dt := now.Sub(lastT); dt >= 500*time.Millisecond {
				speed = (sum - lastB) / dt.Seconds()
				lastT, lastB = now, sum
			}
			pct := 0.0
			if totalSum > 0 {
				pct = sum / totalSum * 100
			}
			r.mu.Lock()
			r.prog.status, r.prog.progress = "downloading", math.Round(pct)
			r.prog.file, r.prog.loaded, r.prog.total = ptr(file), ptr(sum), ptr(totalSum)
			r.prog.speed = ptr(math.Round(speed))
			r.sendLocked(false)
			r.mu.Unlock()
		})
		res.Body.Close()
		stop()
		if err != nil {
			if stalled.Load() && ctx.Err() == nil {
				return errStalled
			}
			if cerr := ctx.Err(); cerr != nil {
				return cerr
			}
			return err
		}
		loadedSum += got
		if total == 0 {
			totalSum += got
		}
	}
	return nil
}

// writeAtomic copies body to dest by way of a temporary file. Each chunk
// goes to onChunk, which keeps the stall timer from firing.
func writeAtomic(dest string, body io.Reader, onChunk func(n int)) error {
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	tmp := dest + ".download"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	ok := false
	defer func() {
		if !ok {
			f.Close()
			os.Remove(tmp)
		}
	}()
	buf := make([]byte, 64<<10)
	for {
		n, rerr := body.Read(buf)
		if n > 0 {
			if _, err := f.Write(buf[:n]); err != nil {
				return err
			}
			onChunk(n)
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
	if err := os.Rename(tmp, dest); err != nil {
		return err
	}
	ok = true
	return nil
}

// fileError is transformers.js's handleError for a remote file.
func fileError(status int, url string) error {
	msg, ok := map[int]string{
		400: "Bad request error occurred while trying to load file",
		401: "Unauthorized access to file",
		403: "Forbidden access to file",
		404: "Could not locate file",
		408: "Request timeout error occurred while trying to load file",
		500: "Internal server error error occurred while trying to load file",
		502: "Bad gateway error occurred while trying to load file",
		503: "Service unavailable error occurred while trying to load file",
		504: "Gateway timeout error occurred while trying to load file",
	}[status]
	if !ok {
		msg = "Error (" + strconv.Itoa(status) + ") occurred while trying to load file"
	}
	return errors.New(msg + `: "` + url + `".`)
}

// sendLocked broadcasts the state (r.mu held): a "downloading" step at
// most every broadcastEvery, anything else at once.
func (r *Runner) sendLocked(force bool) {
	if r.Broadcast == nil {
		return
	}
	now := r.now()
	if !force && now.Sub(r.sentAt) < broadcastEvery {
		return
	}
	r.sentAt = now
	r.Broadcast(r.prog.object())
}

// StartLoad is startDownload (POST /api/local-embeddings/download) for a
// model Go runs, while Go may fetch it: loadModel in the background, the
// state ending "ready" or "error". false: Node's.
func (r *Runner) StartLoad(model string) bool {
	hfID, ok := r.goHF(model)
	if !ok || !r.downloadable() {
		return false
	}
	if r.Loaded(hfID) {
		return true // loadModel: resident, nothing to do
	}
	_, err := r.startLoad(hfID)
	return err == nil
}

// Progress is getProgress() while the state is Go's: a load of Go's in
// flight, or one Go ran since while the Node child holds nothing (a Node
// that has not started holds the initial state). false: not Go's.
func (r *Runner) Progress() (*jsonx.Object, bool) {
	if r == nil {
		return nil, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	switch {
	case len(r.dls) > 0:
	case r.prog.status == "":
		return nil, false
	case r.NodeIdle == nil || !r.NodeIdle():
		return nil, false
	}
	return r.prog.object(), true
}

// cancelDownloadLocked drops hfID's download in flight (its files are
// about to be deleted); r.mu is held.
func (r *Runner) cancelDownloadLocked(hfID string) {
	if d := r.dls[hfID]; d != nil {
		d.cancel()
	}
}
