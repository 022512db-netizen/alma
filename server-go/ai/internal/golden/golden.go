// Package golden replays the golden cases under server-go/ai/testdata: each
// case file holds a fake HTTP response; the TS SDK's output for it (written
// by testdata/gen/*.mjs) lives under testdata/golden. Go tests serve the
// same response from an httptest server and compare their output with the
// golden.
package golden

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/ai/providerutils"
)

// Dir returns server-go/ai/testdata.
func Dir() string {
	_, f, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(f), "..", "..", "testdata")
}

// Response is a recorded fake HTTP response.
type Response struct {
	Status  int               `json:"status"`
	Headers map[string]string `json:"headers"`
	Body    *string           `json:"body"`
	Chunks  []string          `json:"chunks"`
	JSON    json.RawMessage   `json:"json"`
}

// Case is one case file. Raw holds every field for case-specific settings.
type Case struct {
	Name      string
	Pkg       string
	Mode      string          `json:"mode"`
	Options   json.RawMessage `json:"options"`
	Response  *Response       `json:"response"`
	Responses []Response      `json:"responses"`
	Raw       map[string]json.RawMessage
}

// Field decodes case field name into out (false when absent).
func (c Case) Field(name string, out any) bool {
	b, ok := c.Raw[name]
	if !ok {
		return false
	}
	if err := json.Unmarshal(b, out); err != nil {
		panic(fmt.Sprintf("case %s field %s: %v", c.Name, name, err))
	}
	return true
}

// String returns a string field ("" when absent).
func (c Case) String(name string) string {
	var s string
	c.Field(name, &s)
	return s
}

// Load reads testdata/cases/<pkg>/*.json.
func Load(t testing.TB, pkg string) []Case {
	t.Helper()
	dir := filepath.Join(Dir(), "cases", pkg)
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []Case
	for _, e := range ents {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		c := Case{Name: strings.TrimSuffix(e.Name(), ".json"), Pkg: pkg}
		if err := json.Unmarshal(b, &c); err != nil {
			t.Fatalf("%s: %v", e.Name(), err)
		}
		if err := json.Unmarshal(b, &c.Raw); err != nil {
			t.Fatal(err)
		}
		if c.Mode == "" {
			c.Mode = "stream"
		}
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	if len(out) == 0 {
		t.Fatalf("no cases in %s", dir)
	}
	return out
}

// Request is a recorded HTTP request.
type Request struct {
	Method  string            `json:"method"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers"`
	Body    *string           `json:"body"`
}

// Recorder collects the requests a case made.
type Recorder struct {
	mu       sync.Mutex
	Requests []Request
}

// NormalizeUserAgent drops runtime/* tokens (they name the runtime).
func NormalizeUserAgent(ua string) string {
	var keep []string
	for _, t := range strings.Split(ua, " ") {
		if !strings.HasPrefix(t, "runtime/") {
			keep = append(keep, t)
		}
	}
	return strings.Join(keep, " ")
}

// Serve starts an httptest server that answers with the case's response(s)
// and returns a fetch that records each request (with its original URL) and
// forwards it to that server.
func Serve(t testing.TB, c Case) (providerutils.FetchFunc, *Recorder) {
	t.Helper()
	rec := &Recorder{}
	var n int
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		i := n
		n++
		mu.Unlock()
		var resp *Response
		if c.Responses != nil {
			if i < len(c.Responses) {
				resp = &c.Responses[i]
			}
		} else if i == 0 {
			resp = c.Response
		}
		if resp == nil {
			http.Error(w, "no fake response", 599)
			return
		}
		WriteResponse(w, resp)
	}))
	t.Cleanup(srv.Close)
	target, _ := url.Parse(srv.URL)
	client := srv.Client()
	fetch := func(req *http.Request) (*http.Response, error) {
		r := Request{Method: req.Method, URL: req.URL.String(), Headers: map[string]string{}}
		for k, v := range req.Header {
			lk := strings.ToLower(k)
			val := strings.Join(v, ", ")
			if lk == "user-agent" {
				val = NormalizeUserAgent(val)
			}
			r.Headers[lk] = val
		}
		if req.Body != nil {
			b, err := io.ReadAll(req.Body)
			if err != nil {
				return nil, err
			}
			s := string(b)
			r.Body = &s
			req.Body = io.NopCloser(bytes.NewReader(b))
		}
		rec.mu.Lock()
		rec.Requests = append(rec.Requests, r)
		rec.mu.Unlock()
		out := req.Clone(req.Context())
		out.URL.Scheme = target.Scheme
		out.URL.Host = target.Host
		out.Host = target.Host
		out.RequestURI = ""
		return client.Do(out)
	}
	return fetch, rec
}

// WriteResponse writes a fake response, flushing between chunks.
func WriteResponse(w http.ResponseWriter, r *Response) {
	h := r.Headers
	if h == nil {
		ct := "application/json"
		if r.Chunks != nil {
			ct = "text/event-stream"
		}
		h = map[string]string{"content-type": ct}
	}
	for k, v := range h {
		w.Header().Set(k, v)
	}
	status := r.Status
	if status == 0 {
		status = 200
	}
	w.WriteHeader(status)
	chunks := r.Chunks
	if chunks == nil {
		switch {
		case r.JSON != nil:
			chunks = []string{string(r.JSON)}
		case r.Body != nil:
			chunks = []string{*r.Body}
		default:
			chunks = []string{""}
		}
	}
	f, _ := w.(http.Flusher)
	for _, ch := range chunks {
		io.WriteString(w, ch)
		if f != nil {
			f.Flush()
		}
	}
}

// ErrorJSON mirrors lib.mjs errorJSON.
func ErrorJSON(err error) any {
	if err == nil {
		return nil
	}
	name := "Error"
	var ne provider.NamedError
	if errors.As(err, &ne) && ne == err {
		name = ne.Name()
	} else if n, ok := err.(provider.NamedError); ok {
		name = n.Name()
	}
	o := jsjson.Obj("name", name, "message", err.Error())
	var api *provider.APICallError
	if errors.As(err, &api) && api == err {
		if api.StatusCode != 0 {
			o.Set("statusCode", api.StatusCode)
		}
		o.Set("isRetryable", api.IsRetryable)
	}
	return o
}

// CallOptions decodes the case's options.
func (c Case) CallOptions(t testing.TB) provider.CallOptions {
	var o provider.CallOptions
	if len(c.Options) > 0 {
		if err := json.Unmarshal(c.Options, &o); err != nil {
			t.Fatalf("%s options: %v", c.Name, err)
		}
	}
	return o
}

// RunModel mirrors lib.mjs runModelCase.
func RunModel(t testing.TB, model provider.LanguageModel, c Case, rec *Recorder) map[string]any {
	t.Helper()
	opts := c.CallOptions(t)
	g := map[string]any{}
	ctx := context.Background()
	if c.Mode == "stream" {
		r, err := model.DoStream(ctx, opts)
		if err != nil {
			g["error"] = ErrorJSON(err)
		} else {
			parts := []provider.StreamPart{}
			for p := range r.Stream {
				parts = append(parts, p)
			}
			g["stream"] = parts
		}
	} else {
		r, err := model.DoGenerate(ctx, opts)
		if err != nil {
			g["error"] = ErrorJSON(err)
		} else {
			res := jsjson.Obj("content", r.Content, "finishReason", r.FinishReason, "usage", r.Usage)
			if r.ProviderMetadata != nil {
				res.Set("providerMetadata", r.ProviderMetadata)
			}
			w := r.Warnings
			if w == nil {
				w = []provider.Warning{}
			}
			res.Set("warnings", w)
			if r.Response != nil {
				resp := jsjson.NewObject()
				if r.Response.ID != "" {
					resp.Set("id", r.Response.ID)
				}
				if r.Response.Timestamp != nil {
					resp.Set("timestamp", r.Response.Timestamp.UTC().Format("2006-01-02T15:04:05.000Z"))
				}
				if r.Response.ModelID != "" {
					resp.Set("modelId", r.Response.ModelID)
				}
				res.Set("response", resp)
			}
			g["result"] = res
		}
	}
	rec.mu.Lock()
	reqs := append([]Request{}, rec.Requests...)
	rec.mu.Unlock()
	g["requests"] = reqs
	return g
}

// Compare checks got against testdata/golden/<pkg>/<name>.json. Values are
// compared as JSON (object key order ignored; strings, numbers exact).
func Compare(t testing.TB, pkg, name string, got any) {
	t.Helper()
	path := filepath.Join(Dir(), "golden", pkg, name+".json")
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("golden %s: %v", path, err)
	}
	gb, err := jsjson.Marshal(got)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if diff := Diff(want, gb); diff != "" {
		if os.Getenv("GOLDEN_DUMP") != "" {
			os.WriteFile(path+".got", pretty(gb), 0o644)
		}
		t.Errorf("%s/%s mismatch:\n%s", pkg, name, diff)
	}
}

func pretty(b []byte) []byte {
	var v any
	json.Unmarshal(b, &v)
	out, _ := json.MarshalIndent(v, "", "  ")
	return out
}

// Diff returns "" when the JSON documents are equal, else the differing
// paths (at most 20).
func Diff(want, got []byte) string {
	var w, g any
	if err := json.Unmarshal(want, &w); err != nil {
		return "bad want JSON: " + err.Error()
	}
	if err := json.Unmarshal(got, &g); err != nil {
		return "bad got JSON: " + err.Error()
	}
	var out []string
	diffValue("$", w, g, &out)
	if len(out) > 20 {
		out = append(out[:20], "...")
	}
	return strings.Join(out, "\n")
}

func short(v any) string {
	b, _ := json.Marshal(v)
	s := string(b)
	if len(s) > 400 {
		s = s[:400] + "..."
	}
	return s
}

func diffValue(path string, w, g any, out *[]string) {
	if len(*out) > 20 {
		return
	}
	switch wv := w.(type) {
	case map[string]any:
		gv, ok := g.(map[string]any)
		if !ok {
			*out = append(*out, fmt.Sprintf("%s: want %s, got %s", path, short(w), short(g)))
			return
		}
		keys := map[string]bool{}
		for k := range wv {
			keys[k] = true
		}
		for k := range gv {
			keys[k] = true
		}
		ks := make([]string, 0, len(keys))
		for k := range keys {
			ks = append(ks, k)
		}
		sort.Strings(ks)
		for _, k := range ks {
			a, aok := wv[k]
			b, bok := gv[k]
			switch {
			case !aok:
				*out = append(*out, fmt.Sprintf("%s.%s: unexpected %s", path, k, short(b)))
			case !bok:
				*out = append(*out, fmt.Sprintf("%s.%s: missing (want %s)", path, k, short(a)))
			default:
				diffValue(path+"."+k, a, b, out)
			}
		}
	case []any:
		gv, ok := g.([]any)
		if !ok {
			*out = append(*out, fmt.Sprintf("%s: want %s, got %s", path, short(w), short(g)))
			return
		}
		for i := 0; i < len(wv) || i < len(gv); i++ {
			p := fmt.Sprintf("%s[%d]", path, i)
			switch {
			case i >= len(gv):
				*out = append(*out, fmt.Sprintf("%s: missing (want %s)", p, short(wv[i])))
			case i >= len(wv):
				*out = append(*out, fmt.Sprintf("%s: unexpected %s", p, short(gv[i])))
			default:
				diffValue(p, wv[i], gv[i], out)
			}
		}
	default:
		if !reflect.DeepEqual(w, g) {
			*out = append(*out, fmt.Sprintf("%s: want %s, got %s", path, short(w), short(g)))
		}
	}
}
