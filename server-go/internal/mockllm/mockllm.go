// Package mockllm is a deterministic fake LLM HTTP server. It speaks the
// wire formats Alma's providers use — OpenAI chat/completions (the
// openai-compatible SDK behind `custom` providers), OpenAI responses (the
// `openai` provider type), Anthropic messages, Google
// generateContent/streamGenerateContent — plus model listings and
// embeddings. Each test scripts the replies and asserts on the recorded
// requests.
//
//	llm := mockllm.New()
//	defer llm.Close()
//	llm.Enqueue(mockllm.Reply{Text: "hello"})
//	llm.Enqueue(mockllm.Reply{ToolCalls: []mockllm.ToolCall{{Name: "Read", Args: `{"path":"a"}`}}})
//	... point a provider's baseURL at llm.URL + "/v1" ...
//	reqs := llm.Requests()
//
// Routes are matched by path suffix, so any base path works (/v1,
// /api/v3, /v1beta, ...): */chat/completions, */responses, */messages,
// */models/{m}:generateContent, */models/{m}:streamGenerateContent,
// */models, */embeddings, */models/{m}:embedContent,
// */models/{m}:batchEmbedContents. GET */models answers in the Anthropic
// shape when the request carries an anthropic-version or x-api-key header,
// in the Google shape for a /v1beta path, else in the OpenAI shape.
package mockllm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Kind names the API a request was made against.
type Kind string

const (
	KindChat       Kind = "openai-chat"      // POST */chat/completions
	KindResponses  Kind = "openai-responses" // POST */responses
	KindAnthropic  Kind = "anthropic"        // POST */messages
	KindGoogle     Kind = "google"           // POST */models/{m}:(stream)GenerateContent
	KindModels     Kind = "models"           // GET */models
	KindEmbeddings Kind = "embeddings"       // POST */embeddings, :embedContent, :batchEmbedContents
)

// Reply is one scripted model answer. The zero Reply answers with
// DefaultText. Parts are emitted in the order reasoning, text, tool calls.
type Reply struct {
	// Reasoning is streamed as thinking/reasoning deltas before the text.
	Reasoning string
	// ReasoningText sends Reasoning the way DeepSeek's /responses does:
	// response.reasoning_text.* events and a reasoning item whose content
	// holds reasoning_text parts and whose summary is empty.
	ReasoningText bool
	// Text is the assistant text.
	Text string
	// ToolCalls are emitted after the text; the finish reason becomes
	// tool_calls / tool_use / (Google) STOP with functionCall parts.
	ToolCalls []ToolCall
	// Usage overrides the token counts (default: derived from lengths).
	Usage *Usage
	// FinishReason overrides the provider-native finish reason
	// ("stop", "length", "end_turn", "max_tokens", "STOP", ...).
	FinishReason string

	// ChunkSize splits text/reasoning into chunks of that many runes
	// (default: one chunk per word).
	ChunkSize int
	// Delay is slept before every streamed chunk.
	Delay time.Duration
	// Hold keeps a streaming response open after the content (before the
	// finish events) until the client goes away — for stop/abort tests.
	Hold bool
	// Stall holds the request before any response byte (no status, no
	// headers) until the client goes away.
	Stall bool
	// Wait is slept before any response byte, streamed or not (a client
	// that goes away meanwhile counts as an abort).
	Wait time.Duration
	// Gate, when set, holds the request before any response byte (after
	// Wait) until it is closed — for a test that orders the reply after an
	// event it watches for.
	Gate <-chan struct{}
	// StreamError ends a chat/completions stream after the content with an
	// in-stream error chunk (`data: {"error":{"message":StreamError,...}}`)
	// and no finish chunk or [DONE], the way OpenAI-compatible servers
	// report a failure once the 200 is out; a responses stream ends with
	// response.failed carrying it.
	StreamError string
	// StreamErrorType is the in-stream error's type (chat) or code
	// (responses); default "server_error", which Node's retry shell retries.
	StreamErrorType string
	// Truncate ends a chat/completions (or responses) stream after the
	// content with a clean end of body: no finish chunk, no usage, no [DONE]
	// (no response.completed).
	Truncate bool
	// Cut ends a chat/completions (or responses) stream after the content
	// by dropping the connection mid-body (no terminating chunk).
	Cut bool

	// Status, when non-zero, answers with this HTTP status and ErrorBody
	// (default: the provider's own error envelope with ErrorMessage).
	Status       int
	ErrorMessage string
	ErrorBody    string
	// Header is added to the response (e.g. Retry-After for a 429).
	Header http.Header
	// Malformed sends a 200 whose body is not valid for the protocol: a
	// stream that breaks off with a garbage event, or a non-JSON body.
	Malformed bool
}

func (r Reply) streamErrorType() string {
	if r.StreamErrorType != "" {
		return r.StreamErrorType
	}
	return "server_error"
}

// ToolCall is a function call the model makes.
type ToolCall struct {
	ID   string // default: call_<n> / toolu_<n>
	Name string
	Args string // JSON object text; default "{}"
}

// Usage is the token accounting reported with a reply.
type Usage struct {
	Input, Output, Reasoning, CachedInput int
}

// DefaultText answers a request no rule or queued Reply claims.
const DefaultText = "ok"

// Request is one recorded request.
type Request struct {
	Kind   Kind
	Method string
	Path   string
	Query  string
	Header http.Header
	Body   []byte
	// JSON is Body decoded (nil when it is not a JSON object).
	JSON map[string]any
	// Model is the requested model (body "model", or the Google path segment).
	Model  string
	Stream bool
	Time   time.Time
}

type rule struct {
	match func(*Request) bool
	reply Reply
	once  bool
}

// Server is a running mock. All methods are safe for concurrent use.
type Server struct {
	// URL is the server root, e.g. http://127.0.0.1:54321 (no trailing
	// slash). Provider baseURLs are URL+"/v1" (OpenAI, Anthropic) or
	// URL+"/v1beta" (Google).
	URL string

	srv *http.Server
	ln  net.Listener

	mu        sync.Mutex
	cond      *sync.Cond
	queue     []Reply
	rules     []rule
	fallback  *Reply
	models    []string
	dims      int
	embedFunc func(text string, dims int) []float64
	reqs      []Request
	seq       int
	aborts    int
	// embedHold, while set, holds every embeddings request until it is
	// closed or the client goes away (HoldEmbeddings).
	embedHold chan struct{}
}

// New starts a mock on 127.0.0.1 with a random port.
func New() *Server {
	s, err := NewAt("127.0.0.1:0")
	if err != nil {
		panic(fmt.Sprintf("mockllm: listen: %v", err))
	}
	return s
}

// NewAt starts a mock listening on addr.
func NewAt(addr string) (*Server, error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	s := &Server{URL: "http://" + ln.Addr().String(), ln: ln, models: []string{"mock-1"}, dims: 8}
	s.cond = sync.NewCond(&s.mu)
	s.srv = &http.Server{Handler: http.HandlerFunc(s.serve), ReadHeaderTimeout: 10 * time.Second}
	go s.srv.Serve(ln)
	return s, nil
}

// Close stops the server, cutting open streams.
func (s *Server) Close() {
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	_ = s.srv.Shutdown(ctx)
	_ = s.srv.Close()
}

// Enqueue appends replies to the FIFO consumed by generation requests
// (chat, responses, messages, generateContent) that no rule claims.
func (s *Server) Enqueue(r ...Reply) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.queue = append(s.queue, r...)
}

// On answers every generation request match accepts with r (checked before
// the queue, first rule added wins).
func (s *Server) On(match func(*Request) bool, r Reply) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rules = append(s.rules, rule{match: match, reply: r})
}

// Once is On for a single request.
func (s *Server) Once(match func(*Request) bool, r Reply) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rules = append(s.rules, rule{match: match, reply: r, once: true})
}

// SetDefault sets the reply used when neither a rule nor the queue
// answers (default: Reply{Text: DefaultText}).
func (s *Server) SetDefault(r Reply) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fallback = &r
}

// SetModels sets the ids GET */models lists (default ["mock-1"]).
func (s *Server) SetModels(ids ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.models = append([]string(nil), ids...)
}

// SetEmbeddingDims sets the embedding vector length (default 8).
func (s *Server) SetEmbeddingDims(n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dims = n
}

// SetEmbeddingFunc scripts the embedding vectors (nil: Embedding). f gets
// each input text and the configured dimensions.
func (s *Server) SetEmbeddingFunc(f func(text string, dims int) []float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.embedFunc = f
}

// HoldEmbeddings holds every embeddings request from now on, before any
// response byte, until release is called (or the client goes away); the
// requests are recorded when they arrive.
func (s *Server) HoldEmbeddings() (release func()) {
	ch := make(chan struct{})
	s.mu.Lock()
	s.embedHold = ch
	s.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			s.mu.Lock()
			if s.embedHold == ch {
				s.embedHold = nil
			}
			s.mu.Unlock()
			close(ch)
		})
	}
}

// Requests returns a copy of every request received so far.
func (s *Server) Requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Request(nil), s.reqs...)
}

// RequestsOf returns the recorded requests of the given kinds.
func (s *Server) RequestsOf(kinds ...Kind) []Request {
	var out []Request
	for _, r := range s.Requests() {
		for _, k := range kinds {
			if r.Kind == k {
				out = append(out, r)
				break
			}
		}
	}
	return out
}

// Reset forgets recorded requests, rules, the queue and the default.
func (s *Server) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reqs, s.rules, s.queue, s.fallback, s.aborts = nil, nil, nil, nil, 0
}

// WaitFor blocks until some recorded request satisfies pred, or the
// timeout passes; it returns that request.
func (s *Server) WaitFor(timeout time.Duration, pred func(*Request) bool) (Request, bool) {
	deadline := time.Now().Add(timeout)
	timer := time.AfterFunc(timeout, func() { s.mu.Lock(); s.cond.Broadcast(); s.mu.Unlock() })
	defer timer.Stop()
	s.mu.Lock()
	defer s.mu.Unlock()
	seen := 0
	for {
		for ; seen < len(s.reqs); seen++ {
			if pred(&s.reqs[seen]) {
				return s.reqs[seen], true
			}
		}
		if !time.Now().Before(deadline) {
			return Request{}, false
		}
		s.cond.Wait()
	}
}

// IsGeneration reports whether the request asks for a model answer.
func (r *Request) IsGeneration() bool {
	switch r.Kind {
	case KindChat, KindResponses, KindAnthropic, KindGoogle:
		return true
	}
	return false
}

// pick chooses the reply for a generation request.
func (s *Server) pick(req *Request) Reply {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, ru := range s.rules {
		if ru.match(req) {
			if ru.once {
				s.rules = append(s.rules[:i:i], s.rules[i+1:]...)
			}
			return ru.reply
		}
	}
	if len(s.queue) > 0 {
		r := s.queue[0]
		s.queue = s.queue[1:]
		return r
	}
	if s.fallback != nil {
		return *s.fallback
	}
	return Reply{Text: DefaultText}
}

func (s *Server) nextID() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq++
	return s.seq
}

// noteAbort counts a request whose client went away while it was held
// (Reply.Hold / Reply.Stall) or waiting out a Delay.
func (s *Server) noteAbort() {
	s.mu.Lock()
	s.aborts++
	s.cond.Broadcast()
	s.mu.Unlock()
}

// Aborts is how many held or delayed requests saw their client go away:
// the upstream side of "a disconnect cancels the request".
func (s *Server) Aborts() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.aborts
}

// WaitAborts waits until Aborts() >= n; it reports whether that happened
// before the timeout.
func (s *Server) WaitAborts(timeout time.Duration, n int) bool {
	timer := time.AfterFunc(timeout, func() { s.mu.Lock(); s.cond.Broadcast(); s.mu.Unlock() })
	defer timer.Stop()
	deadline := time.Now().Add(timeout)
	s.mu.Lock()
	defer s.mu.Unlock()
	for s.aborts < n {
		if !time.Now().Before(deadline) {
			return false
		}
		s.cond.Wait()
	}
	return true
}

func (s *Server) record(r Request) {
	s.mu.Lock()
	s.reqs = append(s.reqs, r)
	s.cond.Broadcast()
	s.mu.Unlock()
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	req := Request{
		Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery,
		Header: r.Header.Clone(), Body: body, Time: time.Now(),
	}
	if len(bytes.TrimSpace(body)) > 0 {
		var m map[string]any
		if json.Unmarshal(body, &m) == nil {
			req.JSON = m
		}
	}
	if m, ok := req.JSON["model"].(string); ok {
		req.Model = m
	}
	if st, ok := req.JSON["stream"].(bool); ok {
		req.Stream = st
	}
	p := r.URL.Path
	googleModel := func(verb string) bool {
		i := strings.LastIndex(p, "/models/")
		if i < 0 || !strings.HasSuffix(p, ":"+verb) {
			return false
		}
		req.Model = strings.TrimSuffix(p[i+len("/models/"):], ":"+verb)
		return true
	}
	switch {
	case r.Method == http.MethodPost && strings.HasSuffix(p, "/chat/completions"):
		req.Kind = KindChat
	case r.Method == http.MethodPost && strings.HasSuffix(p, "/responses"):
		req.Kind = KindResponses
	case r.Method == http.MethodPost && strings.HasSuffix(p, "/messages"):
		req.Kind = KindAnthropic
	case r.Method == http.MethodPost && googleModel("streamGenerateContent"):
		req.Kind, req.Stream = KindGoogle, true
	case r.Method == http.MethodPost && googleModel("generateContent"):
		req.Kind = KindGoogle
	case r.Method == http.MethodPost && (strings.HasSuffix(p, "/embeddings") || googleModel("embedContent") || googleModel("batchEmbedContents")):
		req.Kind = KindEmbeddings
	case r.Method == http.MethodGet && (strings.HasSuffix(p, "/models") || strings.HasSuffix(p, "/models/")):
		req.Kind = KindModels
	}
	s.record(req)

	switch req.Kind {
	case KindModels:
		s.serveModels(w, &req)
		return
	case KindEmbeddings:
		s.mu.Lock()
		hold := s.embedHold
		s.mu.Unlock()
		if hold != nil {
			select {
			case <-hold:
			case <-r.Context().Done():
				return
			}
		}
		s.serveEmbeddings(w, &req)
		return
	case "":
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprintf(w, `{"error":{"message":"mockllm: no route for %s %s","type":"not_found"}}`, r.Method, p)
		return
	}

	reply := s.pick(&req)
	for k, vs := range reply.Header {
		for _, v := range vs {
			w.Header().Add(k, v)
		}
	}
	if reply.Stall {
		<-r.Context().Done()
		s.noteAbort()
		return
	}
	if reply.Wait > 0 {
		select {
		case <-time.After(reply.Wait):
		case <-r.Context().Done():
			s.noteAbort()
			return
		}
	}
	if reply.Gate != nil {
		select {
		case <-reply.Gate:
		case <-r.Context().Done():
			s.noteAbort()
			return
		}
	}
	if reply.Status != 0 {
		writeError(w, req.Kind, reply)
		return
	}
	g := &gen{s: s, w: w, r: r, req: &req, reply: reply}
	switch req.Kind {
	case KindChat:
		g.chat()
	case KindResponses:
		g.responses()
	case KindAnthropic:
		g.anthropic()
	case KindGoogle:
		g.google()
	}
}

func writeError(w http.ResponseWriter, kind Kind, r Reply) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(r.Status)
	if r.ErrorBody != "" {
		io.WriteString(w, r.ErrorBody)
		return
	}
	msg := r.ErrorMessage
	if msg == "" {
		msg = fmt.Sprintf("mockllm scripted error %d", r.Status)
	}
	var v any
	switch kind {
	case KindAnthropic:
		t := "api_error"
		switch r.Status {
		case 400:
			t = "invalid_request_error"
		case 401:
			t = "authentication_error"
		case 429:
			t = "rate_limit_error"
		case 529:
			t = "overloaded_error"
		}
		v = map[string]any{"type": "error", "error": map[string]any{"type": t, "message": msg}}
	case KindGoogle:
		st := "INTERNAL"
		switch r.Status {
		case 400:
			st = "INVALID_ARGUMENT"
		case 429:
			st = "RESOURCE_EXHAUSTED"
		}
		v = map[string]any{"error": map[string]any{"code": r.Status, "message": msg, "status": st}}
	default:
		t := "server_error"
		if r.Status == 429 {
			t = "rate_limit_exceeded"
		} else if r.Status < 500 {
			t = "invalid_request_error"
		}
		v = map[string]any{"error": map[string]any{"message": msg, "type": t, "code": nil}}
	}
	json.NewEncoder(w).Encode(v)
}

func (s *Server) serveModels(w http.ResponseWriter, req *Request) {
	s.mu.Lock()
	ids := append([]string(nil), s.models...)
	s.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	switch {
	case req.Header.Get("anthropic-version") != "" || req.Header.Get("x-api-key") != "":
		data := []any{}
		for _, id := range ids {
			data = append(data, map[string]any{"id": id, "type": "model", "display_name": id, "created_at": "2025-01-01T00:00:00Z"})
		}
		first, last := "", ""
		if len(ids) > 0 {
			first, last = ids[0], ids[len(ids)-1]
		}
		json.NewEncoder(w).Encode(map[string]any{"data": data, "has_more": false, "first_id": first, "last_id": last})
	case strings.Contains(req.Path, "/v1beta/") || req.Header.Get("x-goog-api-key") != "":
		ms := []any{}
		for _, id := range ids {
			ms = append(ms, map[string]any{
				"name": "models/" + id, "displayName": id, "inputTokenLimit": 1048576, "outputTokenLimit": 65536,
				"supportedGenerationMethods": []string{"generateContent", "countTokens"},
			})
		}
		json.NewEncoder(w).Encode(map[string]any{"models": ms})
	default:
		data := []any{}
		for _, id := range ids {
			data = append(data, map[string]any{"id": id, "object": "model", "created": 1700000000, "owned_by": "mockllm"})
		}
		json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": data})
	}
}

// Embedding is the deterministic vector mockllm returns for text.
func Embedding(text string, dims int) []float64 {
	v := make([]float64, dims)
	var h uint32 = 2166136261
	for i := 0; i < dims; i++ {
		for _, b := range []byte(text) {
			h ^= uint32(b)
			h *= 16777619
		}
		h ^= uint32(i)
		h *= 16777619
		v[i] = float64(int(h%2000)-1000) / 1000
	}
	return v
}

func (s *Server) serveEmbeddings(w http.ResponseWriter, req *Request) {
	s.mu.Lock()
	dims := s.dims
	Embedding := Embedding
	if s.embedFunc != nil {
		Embedding = s.embedFunc
	}
	s.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if strings.HasSuffix(req.Path, ":embedContent") {
		json.NewEncoder(w).Encode(map[string]any{"embedding": map[string]any{"values": Embedding(googleContentText(req.JSON["content"]), dims)}})
		return
	}
	if strings.HasSuffix(req.Path, ":batchEmbedContents") {
		out := []any{}
		reqs, _ := req.JSON["requests"].([]any)
		for _, r := range reqs {
			m, _ := r.(map[string]any)
			out = append(out, map[string]any{"values": Embedding(googleContentText(m["content"]), dims)})
		}
		json.NewEncoder(w).Encode(map[string]any{"embeddings": out})
		return
	}
	var inputs []string
	switch in := req.JSON["input"].(type) {
	case string:
		inputs = []string{in}
	case []any:
		for _, x := range in {
			if t, ok := x.(string); ok {
				inputs = append(inputs, t)
			} else {
				b, _ := json.Marshal(x)
				inputs = append(inputs, string(b))
			}
		}
	}
	data := []any{}
	tokens := 0
	for i, t := range inputs {
		data = append(data, map[string]any{"object": "embedding", "index": i, "embedding": Embedding(t, dims)})
		tokens += approxTokens(t)
	}
	json.NewEncoder(w).Encode(map[string]any{
		"object": "list", "data": data, "model": req.Model,
		"usage": map[string]any{"prompt_tokens": tokens, "total_tokens": tokens},
	})
}

func googleContentText(c any) string {
	m, _ := c.(map[string]any)
	parts, _ := m["parts"].([]any)
	var sb strings.Builder
	for _, p := range parts {
		pm, _ := p.(map[string]any)
		if t, ok := pm["text"].(string); ok {
			sb.WriteString(t)
		}
	}
	return sb.String()
}

func approxTokens(s string) int {
	n := (len(s) + 3) / 4
	if n == 0 && s != "" {
		n = 1
	}
	return n
}

// LastUserText returns the text of the last user message in a generation
// request, whatever its wire format.
func (r *Request) LastUserText() string {
	switch r.Kind {
	case KindChat, KindAnthropic:
		msgs, _ := r.JSON["messages"].([]any)
		for i := len(msgs) - 1; i >= 0; i-- {
			m, _ := msgs[i].(map[string]any)
			if m["role"] == "user" {
				return contentText(m["content"])
			}
		}
	case KindResponses:
		switch in := r.JSON["input"].(type) {
		case string:
			return in
		case []any:
			for i := len(in) - 1; i >= 0; i-- {
				m, _ := in[i].(map[string]any)
				if m["role"] == "user" {
					return contentText(m["content"])
				}
			}
		}
	case KindGoogle:
		cs, _ := r.JSON["contents"].([]any)
		for i := len(cs) - 1; i >= 0; i-- {
			m, _ := cs[i].(map[string]any)
			if m["role"] == "user" {
				if t := googleContentText(m); t != "" {
					return t
				}
			}
		}
	}
	return ""
}

func contentText(c any) string {
	switch v := c.(type) {
	case string:
		return v
	case []any:
		var sb strings.Builder
		for _, p := range v {
			pm, _ := p.(map[string]any)
			if t, ok := pm["text"].(string); ok {
				if sb.Len() > 0 {
					sb.WriteString("\n")
				}
				sb.WriteString(t)
			}
		}
		return sb.String()
	}
	return ""
}

// ToolNames returns the names of the tools the request offers the model.
func (r *Request) ToolNames() []string {
	var out []string
	switch r.Kind {
	case KindGoogle:
		tools, _ := r.JSON["tools"].([]any)
		for _, t := range tools {
			tm, _ := t.(map[string]any)
			fds, _ := tm["functionDeclarations"].([]any)
			for _, fd := range fds {
				fm, _ := fd.(map[string]any)
				if n, ok := fm["name"].(string); ok {
					out = append(out, n)
				}
			}
		}
	default:
		tools, _ := r.JSON["tools"].([]any)
		for _, t := range tools {
			tm, _ := t.(map[string]any)
			if n, ok := tm["name"].(string); ok { // anthropic, responses
				out = append(out, n)
			} else if fn, ok := tm["function"].(map[string]any); ok { // chat
				if n, ok := fn["name"].(string); ok {
					out = append(out, n)
				}
			}
		}
	}
	return out
}

// HasToolResult reports whether the request carries the result of the tool
// call with this id back to the model.
func (r *Request) HasToolResult(callID string) bool {
	return bytes.Contains(r.Body, []byte(`"`+callID+`"`)) &&
		(bytes.Contains(r.Body, []byte(`"tool"`)) || bytes.Contains(r.Body, []byte(`"tool_result"`)) ||
			bytes.Contains(r.Body, []byte(`"function_call_output"`)) || bytes.Contains(r.Body, []byte(`"functionResponse"`)))
}

// MatchUserText matches generation requests whose last user message
// contains substr.
func MatchUserText(substr string) func(*Request) bool {
	return func(r *Request) bool { return r.IsGeneration() && strings.Contains(r.LastUserText(), substr) }
}

// MatchModel matches generation requests for model id.
func MatchModel(id string) func(*Request) bool {
	return func(r *Request) bool { return r.IsGeneration() && r.Model == id }
}
