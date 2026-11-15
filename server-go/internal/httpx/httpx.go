// Package httpx answers HTTP requests the way the Node server's Express app
// does, so a route moved to Go is byte-compatible with the one it replaces:
// cors() (Access-Control-Allow-Origin: *), X-Powered-By, res.json's
// Content-Type, the weak ETag and the 304 freshness check of res.send.
package httpx

import (
	"bytes"
	"crypto/sha1"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// ErrDefer, returned by a Go handler before it has written anything, hands
// the request to the Node server unchanged (its body is replayed). Handlers
// use it for every input whose exact Node behavior they do not reproduce.
var ErrDefer = errors.New("httpx: defer to the Node server")

// BodyLimit is express.json's limit (50mb, in body-parser's 1024 units).
const BodyLimit = 50 * 1024 * 1024

// JSON sends v as res.json does (status, then JSON.stringify of v).
func JSON(w http.ResponseWriter, r *http.Request, status int, v any) {
	b := jsonBufs.Get().(*bytes.Buffer)
	b.Reset()
	jsonx.MarshalTo(b, v)
	Send(w, r, status, "application/json; charset=utf-8", b.Bytes())
	if b.Cap() <= 8<<20 {
		jsonBufs.Put(b)
	}
}

// jsonBufs keeps response buffers between requests: a thread list is
// hundreds of KB, which a fresh buffer reached by doubling, every time.
var jsonBufs = sync.Pool{New: func() any { return new(bytes.Buffer) }}

// Error sends {"error": msg}.
func Error(w http.ResponseWriter, r *http.Request, status int, msg string) {
	o := jsonx.NewObject()
	o.Set("error", msg)
	JSON(w, r, status, o)
}

// Common sets the headers every Express response carries.
func Common(h http.Header) {
	h.Set("X-Powered-By", "Express")
	h.Set("Access-Control-Allow-Origin", "*")
}

// NoContent is res.status(204).send().
func NoContent(w http.ResponseWriter) {
	Common(w.Header())
	w.WriteHeader(http.StatusNoContent)
}

// Send is res.send(body) with a Content-Type already chosen.
func Send(w http.ResponseWriter, r *http.Request, status int, contentType string, body []byte) {
	h := w.Header()
	Common(h)
	if status == http.StatusNoContent || status == http.StatusNotModified {
		w.WriteHeader(status)
		return
	}
	etag := ETag(body)
	h.Set("ETag", etag)
	if Fresh(r, status, etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	h.Set("Content-Type", contentType)
	h.Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(status)
	if r.Method != http.MethodHead {
		_, _ = w.Write(body)
	}
}

// ETag is the `etag` package's weak tag, Express's default.
func ETag(body []byte) string {
	sum := sha1.Sum(body)
	hash := base64.StdEncoding.EncodeToString(sum[:])[:27]
	return `W/"` + strconv.FormatInt(int64(len(body)), 16) + "-" + hash + `"`
}

var noCacheRe = regexp.MustCompile(`(?:^|,)\s*?no-cache\s*?(?:,|$)`)

// Fresh is Express's req.fresh for a response with this status and ETag
// (and no Last-Modified).
func Fresh(r *http.Request, status int, etag string) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	if !(status >= 200 && status < 300) && status != http.StatusNotModified {
		return false
	}
	noneMatch := r.Header.Get("If-None-Match")
	modifiedSince := r.Header.Get("If-Modified-Since")
	if noneMatch == "" && modifiedSince == "" {
		return false
	}
	if noCacheRe.MatchString(r.Header.Get("Cache-Control")) {
		return false
	}
	if noneMatch != "" && noneMatch != "*" {
		matched := false
		for _, m := range strings.Split(noneMatch, ",") {
			m = strings.TrimSpace(m)
			if m == etag || m == "W/"+etag || "W/"+m == etag {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	// If-Modified-Since against a response with no Last-Modified is stale.
	return modifiedSince == ""
}

// ReadBody reads at most limit+1 bytes. over reports a body past the
// limit; the request's Body is replaced so it can still be read (or
// proxied) from the start.
func ReadBody(r *http.Request, limit int64) (body []byte, over bool, err error) {
	if r.Body == nil || r.Body == http.NoBody {
		return nil, false, nil
	}
	orig := r.Body
	body, err = io.ReadAll(io.LimitReader(orig, limit+1))
	over = int64(len(body)) > limit
	r.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(body), orig), orig}
	return body, over, err
}

// JSONBody is the common case of express.json(): a utf-8 application/json
// request whose body is a JSON object. ok=false for anything else (another
// content type or charset, Content-Encoding, an empty, invalid, oversized
// or non-object body), which the caller defers to Node.
func JSONBody(r *http.Request, body []byte, over bool) (*jsonx.Object, bool) {
	if over || len(body) == 0 || r.Header.Get("Content-Encoding") != "" {
		return nil, false
	}
	ct := strings.ToLower(r.Header.Get("Content-Type"))
	mt, params, _ := strings.Cut(ct, ";")
	if strings.TrimSpace(mt) != "application/json" {
		return nil, false
	}
	for _, p := range strings.Split(params, ";") {
		k, v, _ := strings.Cut(strings.TrimSpace(p), "=")
		if k == "charset" && strings.Trim(v, `"`) != "utf-8" {
			return nil, false
		}
	}
	v, err := jsonx.Parse(body)
	if err != nil {
		return nil, false
	}
	o, ok := jsonx.AsObject(v)
	return o, ok
}
