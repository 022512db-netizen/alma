//go:build contract

// Helpers for the black-box contract suite. Tests talk to the server at
// ALMA_CT_URL over HTTP and WebSocket only; they never import server code,
// so the same suite judges the Node server and the Go server.
//
// Conventions (see ../PLAN.md, "How to add a contract test"):
//   - one file per route group: ct_<group>_test.go;
//   - every test creates the resources it needs (ctThread, ctProvider, ...)
//     and the helpers delete them in t.Cleanup; settings changes go through
//     ctPatchSettings, which restores the previous values;
//   - each route a test exercises is declared in the test body with a
//     `// route: METHOD /path` comment (path exactly as the server registers
//     it, e.g. /api/threads/:id; WebSockets as `// route: WS /ws/threads`);
//     scripts/routes.sh turns those into ROUTES.md's covered-by column.
package contract

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

var ctBase string

func TestMain(m *testing.M) {
	ctBase = strings.TrimRight(os.Getenv("ALMA_CT_URL"), "/")
	if ctBase == "" {
		fmt.Println("contract: ALMA_CT_URL is not set; run server-go/scripts/contract.sh")
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// ctServer names the implementation under test ("node" or "go"), for the
// rare test that documents a known divergence.
func ctServer() string { return os.Getenv("ALMA_CT_SERVER") }

// uniq returns prefix plus a random suffix, for resource ids and names
// that must not collide with other tests (or earlier runs).
func uniq(prefix string) string {
	b := make([]byte, 5)
	rand.Read(b)
	return prefix + "-" + hex.EncodeToString(b)
}

// ---- HTTP --------------------------------------------------------------

type ctResp struct {
	Status int
	Header http.Header
	Body   []byte
	t      *testing.T
	what   string
}

// JSON decodes the body (numbers as float64).
func (r *ctResp) JSON() any {
	r.t.Helper()
	var v any
	if err := json.Unmarshal(r.Body, &v); err != nil {
		r.t.Fatalf("%s: body is not JSON (%v): %.300s", r.what, err, r.Body)
	}
	return v
}

// Obj decodes a JSON object body.
func (r *ctResp) Obj() map[string]any {
	r.t.Helper()
	m, ok := r.JSON().(map[string]any)
	if !ok {
		r.t.Fatalf("%s: body is not a JSON object: %.300s", r.what, r.Body)
	}
	return m
}

// Arr decodes a JSON array body.
func (r *ctResp) Arr() []any {
	r.t.Helper()
	a, ok := r.JSON().([]any)
	if !ok {
		r.t.Fatalf("%s: body is not a JSON array: %.300s", r.what, r.Body)
	}
	return a
}

// Want fails the test unless the status is one of codes.
func (r *ctResp) Want(codes ...int) *ctResp {
	r.t.Helper()
	for _, c := range codes {
		if r.Status == c {
			return r
		}
	}
	r.t.Fatalf("%s: status %d, want %v; body: %.500s", r.what, r.Status, codes, r.Body)
	return r
}

type ctClient struct {
	t    *testing.T
	base string
	hc   *http.Client
	hdr  http.Header
}

func newClient(t *testing.T) *ctClient {
	return &ctClient{t: t, base: ctBase, hc: &http.Client{Timeout: 60 * time.Second}, hdr: http.Header{}}
}

// do sends a request; body is JSON-encoded unless it is nil, []byte or
// io.Reader.
func (c *ctClient) do(method, path string, body any) *ctResp {
	c.t.Helper()
	var rd io.Reader
	ctype := ""
	switch b := body.(type) {
	case nil:
	case []byte:
		rd = bytes.NewReader(b)
	case io.Reader:
		rd = b
	default:
		buf, err := json.Marshal(b)
		if err != nil {
			c.t.Fatal(err)
		}
		rd = bytes.NewReader(buf)
		ctype = "application/json"
	}
	req, err := http.NewRequest(method, c.base+path, rd)
	if err != nil {
		c.t.Fatal(err)
	}
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	for k, vs := range c.hdr {
		req.Header[k] = vs
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		c.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		c.t.Fatalf("%s %s: read body: %v", method, path, err)
	}
	return &ctResp{Status: resp.StatusCode, Header: resp.Header, Body: data, t: c.t, what: method + " " + path}
}

func (c *ctClient) get(path string) *ctResp           { c.t.Helper(); return c.do(http.MethodGet, path, nil) }
func (c *ctClient) post(path string, b any) *ctResp   { c.t.Helper(); return c.do(http.MethodPost, path, b) }
func (c *ctClient) put(path string, b any) *ctResp    { c.t.Helper(); return c.do(http.MethodPut, path, b) }
func (c *ctClient) patch(path string, b any) *ctResp  { c.t.Helper(); return c.do(http.MethodPatch, path, b) }
func (c *ctClient) del(path string) *ctResp           { c.t.Helper(); return c.do(http.MethodDelete, path, nil) }
func (c *ctClient) delBody(path string, b any) *ctResp { c.t.Helper(); return c.do(http.MethodDelete, path, b) }

// esc path-escapes one segment.
func esc(s string) string { return url.PathEscape(s) }

// eventually polls fn until it returns true or the timeout passes.
func eventually(t *testing.T, timeout time.Duration, what string, fn func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		if fn() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out after %s waiting for %s", timeout, what)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// ---- JSON shape assertions --------------------------------------------

// A shape describes a JSON value:
//   - "string", "number", "bool", "object", "array", "null", "any", or a
//     union like "string|null"; any other string is that exact string value;
//   - obj{...}: an object with these keys (a key ending in "?" may be
//     absent; other keys are allowed);
//   - arr{elem}: an array whose every element has shape elem;
//   - a non-string scalar (float64, bool): that exact value.
type obj map[string]any
type arr []any

// assertShape fails the test when v does not have the shape.
// originRefused is originguard.Message: what a web page gets.
const originRefused = "This page may not use Alma's local API. To allow its address, set ALMA_ALLOWED_ORIGINS on the server."

func assertShape(t *testing.T, what string, v any, shape any) {
	t.Helper()
	if errs := shapeErrors("$", v, shape); len(errs) > 0 {
		b, _ := json.Marshal(v)
		t.Fatalf("%s: shape mismatch:\n  %s\nvalue: %.800s", what, strings.Join(errs, "\n  "), b)
	}
}

var shapeTypes = map[string]bool{"string": true, "number": true, "bool": true, "object": true, "array": true, "null": true, "any": true}

func jsonType(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case string:
		return "string"
	case float64, int, int64:
		return "number"
	case bool:
		return "bool"
	case map[string]any:
		return "object"
	case []any:
		return "array"
	}
	return fmt.Sprintf("%T", v)
}

func shapeErrors(path string, v any, shape any) []string {
	switch s := shape.(type) {
	case string:
		alts := strings.Split(s, "|")
		for _, alt := range alts {
			if !shapeTypes[alt] {
				// Not a type spec: the exact string value.
				if v != s {
					return []string{fmt.Sprintf("%s: got %v, want %q", path, v, s)}
				}
				return nil
			}
		}
		got := jsonType(v)
		for _, alt := range alts {
			if alt == "any" || alt == got {
				return nil
			}
		}
		return []string{fmt.Sprintf("%s: got %s, want %s", path, got, s)}
	case obj:
		m, ok := v.(map[string]any)
		if !ok {
			return []string{fmt.Sprintf("%s: got %s, want object", path, jsonType(v))}
		}
		var errs []string
		keys := make([]string, 0, len(s))
		for k := range s {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			name, optional := strings.CutSuffix(k, "?")
			val, present := m[name]
			if !present {
				if !optional {
					errs = append(errs, fmt.Sprintf("%s.%s: missing", path, name))
				}
				continue
			}
			errs = append(errs, shapeErrors(path+"."+name, val, s[k])...)
		}
		return errs
	case arr:
		a, ok := v.([]any)
		if !ok {
			return []string{fmt.Sprintf("%s: got %s, want array", path, jsonType(v))}
		}
		if len(s) == 0 {
			return nil
		}
		var errs []string
		for i, e := range a {
			errs = append(errs, shapeErrors(fmt.Sprintf("%s[%d]", path, i), e, s[0])...)
		}
		return errs
	default:
		if v != shape {
			return []string{fmt.Sprintf("%s: got %v, want %v", path, v, shape)}
		}
		return nil
	}
}

// dig walks maps (string keys) and arrays (int indexes).
func dig(v any, path ...any) any {
	for _, p := range path {
		switch k := p.(type) {
		case string:
			m, _ := v.(map[string]any)
			v = m[k]
		case int:
			a, _ := v.([]any)
			if k < 0 || k >= len(a) {
				return nil
			}
			v = a[k]
		}
	}
	return v
}

func str(v any) string { s, _ := v.(string); return s }

// ---- WebSocket ---------------------------------------------------------

// ctWS is a WebSocket client that records every JSON message it receives.
type ctWS struct {
	t    *testing.T
	conn *websocket.Conn
	mu   sync.Mutex
	cond *sync.Cond
	msgs []map[string]any
	raws []string // the frames of msgs, as sent
	err  error
}

// wsDial connects to path (e.g. "/ws/threads") and reads in the background
// until the test ends.
func wsDial(t *testing.T, path string) *ctWS {
	t.Helper()
	u := "ws" + strings.TrimPrefix(ctBase, "http") + path
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, u, nil)
	if err != nil {
		t.Fatalf("dial %s: %v", path, err)
	}
	conn.SetReadLimit(64 << 20)
	w := &ctWS{t: t, conn: conn}
	w.cond = sync.NewCond(&w.mu)
	go func() {
		for {
			_, data, err := conn.Read(context.Background())
			w.mu.Lock()
			if err != nil {
				w.err = err
				w.cond.Broadcast()
				w.mu.Unlock()
				return
			}
			var m map[string]any
			w.raws = append(w.raws, string(data))
			if json.Unmarshal(data, &m) == nil {
				w.msgs = append(w.msgs, m)
			} else {
				w.msgs = append(w.msgs, map[string]any{"$raw": string(data)})
			}
			w.cond.Broadcast()
			w.mu.Unlock()
		}
	}()
	t.Cleanup(func() { conn.Close(websocket.StatusNormalClosure, "") })
	return w
}

// send writes v as a JSON text message.
func (w *ctWS) send(v any) {
	w.t.Helper()
	b, _ := json.Marshal(v)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := w.conn.Write(ctx, websocket.MessageText, b); err != nil {
		w.t.Fatalf("ws send: %v", err)
	}
}

// synced returns once every frame the server wrote before this call has
// been recorded: a ping goes out on the same connection, and its pong is
// read by the reader goroutine only after the frames ahead of it. A frame
// the server sent before an HTTP answer is then in raws, however slow the
// reader; one sent after it may or may not be.
func (w *ctWS) synced() {
	w.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := w.conn.Ping(ctx); err != nil {
		w.t.Fatalf("ws ping: %v", err)
	}
}

// mark returns the number of messages received so far, for waitFor.
func (w *ctWS) mark() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.msgs)
}

// rawSince returns the frames received after mark, byte for byte.
func (w *ctWS) rawSince(mark int) []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	if mark > len(w.raws) {
		return nil
	}
	return append([]string(nil), w.raws[mark:]...)
}

// since returns the messages received after mark.
func (w *ctWS) since(mark int) []map[string]any {
	w.mu.Lock()
	defer w.mu.Unlock()
	if mark > len(w.msgs) {
		return nil
	}
	return append([]map[string]any(nil), w.msgs[mark:]...)
}

// waitFor returns the first message after mark that pred accepts, failing
// the test after timeout.
func (w *ctWS) waitFor(mark int, timeout time.Duration, what string, pred func(map[string]any) bool) map[string]any {
	w.t.Helper()
	m, ok := w.tryWaitFor(mark, timeout, pred)
	if !ok {
		var types []string
		for _, x := range w.since(mark) {
			types = append(types, str(x["type"]))
		}
		w.t.Fatalf("ws: timed out after %s waiting for %s; got types %v", timeout, what, types)
	}
	return m
}

func (w *ctWS) tryWaitFor(mark int, timeout time.Duration, pred func(map[string]any) bool) (map[string]any, bool) {
	deadline := time.Now().Add(timeout)
	timer := time.AfterFunc(timeout, func() { w.mu.Lock(); w.cond.Broadcast(); w.mu.Unlock() })
	defer timer.Stop()
	w.mu.Lock()
	defer w.mu.Unlock()
	i := mark
	for {
		for ; i < len(w.msgs); i++ {
			if pred(w.msgs[i]) {
				return w.msgs[i], true
			}
		}
		if w.err != nil || !time.Now().Before(deadline) {
			return nil, false
		}
		w.cond.Wait()
	}
}

// isType matches messages whose "type" is one of types.
func isType(types ...string) func(map[string]any) bool {
	return func(m map[string]any) bool {
		for _, t := range types {
			if m["type"] == t {
				return true
			}
		}
		return false
	}
}

// ---- resources ---------------------------------------------------------

// ctLLM starts a mock LLM for this test.
func ctLLM(t *testing.T) *mockllm.Server {
	s := mockllm.New()
	t.Cleanup(s.Close)
	return s
}

// ctProvider creates a provider of type typ (custom, openai, anthropic,
// google) pointing at llm with one enabled model, deletes it when the test
// ends, and returns the provider object and the "providerId:modelId"
// string chat requests use.
func ctProvider(t *testing.T, c *ctClient, llm *mockllm.Server, typ string) (map[string]any, string) {
	t.Helper()
	id := uniq("ct-" + typ)
	model := "mock-" + typ
	base := llm.URL + "/v1"
	if typ == "google" {
		base = llm.URL + "/v1beta"
	}
	body := map[string]any{
		"id": id, "name": "CT " + typ, "type": typ, "apiKey": "ct-key", "baseURL": base,
		"enabled": true, "models": []string{model},
	}
	if typ == "custom" {
		body["apiFormat"] = "openai-chat"
	}
	p := c.post("/api/providers", body).Want(201).Obj()
	t.Cleanup(func() { c.del("/api/providers/" + esc(id)) })
	return p, id + ":" + model
}

// ctThread creates a thread (extra fields merged into the body) and deletes
// it when the test ends.
func ctThread(t *testing.T, c *ctClient, extra map[string]any) map[string]any {
	t.Helper()
	body := map[string]any{"title": uniq("ct thread")}
	for k, v := range extra {
		body[k] = v
	}
	th := c.post("/api/threads", body).Want(200, 201).Obj()
	id := str(th["id"])
	if id == "" {
		t.Fatalf("POST /api/threads: no id in %v", th)
	}
	t.Cleanup(func() { c.del("/api/threads/" + esc(id)) })
	return th
}

// ctPatchSettings applies patch via PUT /api/settings and restores the
// touched top-level sections when the test ends.
func ctPatchSettings(t *testing.T, c *ctClient, patch map[string]any) map[string]any {
	t.Helper()
	before := c.get("/api/settings").Want(200).Obj()
	restore := map[string]any{}
	for k := range patch {
		if v, ok := before[k]; ok {
			restore[k] = v
		}
	}
	t.Cleanup(func() {
		if len(restore) > 0 {
			c.put("/api/settings", restore)
		}
	})
	return c.put("/api/settings", patch).Want(200).Obj()
}
