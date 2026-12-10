// Package llmproxy serves the OpenAI Responses API and Anthropic Messages
// API proxy routes (electron/responses-api.ts, electron/anthropic-api.ts)
// over a provider's Chat Completions endpoint, with the Responses API as
// the fallback for a model that is not a chat model.
//
// The prepare step (provider lookup, request schema, the OpenAI SDK's
// request shape, the model API-type cache) runs in Go: prepare.go for the
// Anthropic route (G271), prepare_responses.go for the Responses route
// (G272); whatever Go's prepare does not mirror asks Node's
// /__alma_go/proxy/prepare (go-proxy-bridge.ts) for the first upstream
// request. Go then streams and converts. Whatever Go
// cannot send (plugin and Google providers, useResponsesAPI, a "system"
// proxy it cannot resolve, ...) is deferred to Node before anything is
// written.
package llmproxy

import (
	"context"
	"math"
	"math/rand/v2"
	"net/http"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/providers"
	"github.com/yetone/alma/server-go/internal/router"
)

// Group is the route group's kill-switch name.
const Group = "llm-proxy"

// Bridge is the part of nodebridge.Client the routes use.
type Bridge interface {
	ProxyPrepare(ctx context.Context, route, providerID, authorization string, hasAuth bool, body any) (*jsonx.Object, error)
	ProxyJSONError(ctx context.Context, text string) (string, error)
	ProxyAPIType(ctx context.Context, baseURL, model, typ string) error
}

// Fetcher sends the upstream requests (providers.Streamer).
type Fetcher interface {
	Preflight(ctx context.Context, plain bool, req providers.StreamRequest) error
	Bare(ctx context.Context, req providers.StreamRequest) (*providers.StreamResponse, error)
	Net(ctx context.Context, req providers.StreamRequest) (*providers.StreamResponse, error)
}

// Service serves the routes.
type Service struct {
	Bridge Bridge
	Fetch  Fetcher
	// Sleep, Now and Rand replace the SDK's retry wait, clock and jitter
	// (tests).
	Sleep func(ctx context.Context, d time.Duration)
	Now   func() time.Time
	Rand  func() float64
	// Prepare is the routes' prepare step in Go (G271, G272); nil asks
	// Node's for every request.
	Prepare *Preparer
	// NodeIdle reports a parked Node sidecar: the API type Go learns is
	// then kept in Go only, not sent to wake it.
	NodeIdle func() bool

	typesMu  sync.Mutex
	apiTypes map[string]string
}

func (s *Service) sleep(ctx context.Context, d time.Duration) {
	if s.Sleep != nil {
		s.Sleep(ctx, d)
		return
	}
	if d <= 0 {
		return
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
	case <-ctx.Done():
	}
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) random() float64 {
	if s.Rand != nil {
		return s.Rand()
	}
	return rand.Float64()
}

// conv is one request's conversion: ctx ends when the client goes away.
type conv struct {
	ctx context.Context
	svc *Service
}

// Register adds the three routes.
func (s *Service) Register(r *router.Registry) {
	for _, p := range []string{"/proxy/:providerId/v1/responses", "/proxy/:providerId/responses"} {
		r.Handle(http.MethodPost, p, Group, true, s.handler("responses"))
	}
	r.Handle(http.MethodPost, "/anthropic-proxy/:providerId/v1/messages", Group, true, s.handler("anthropic"))
}

func (s *Service) handler(route string) router.Handler {
	return func(w http.ResponseWriter, r *http.Request, raw []byte, over bool) error {
		return s.handle(route, w, r, raw, over)
	}
}

func (s *Service) handle(route string, w http.ResponseWriter, r *http.Request, raw []byte, over bool) error {
	body, ok := httpx.JSONBody(r, raw, over)
	if !ok {
		return httpx.ErrDefer
	}
	auths := r.Header.Values("Authorization")
	auth := ""
	if len(auths) > 0 {
		auth = auths[0]
	}
	ctx := r.Context()
	var ans *jsonx.Object
	switch route {
	case "anthropic":
		ans = s.prepareAnthropic(ctx, router.Param(r, "providerId"), body)
	case "responses":
		ans = s.prepareResponses(ctx, router.Param(r, "providerId"), auth, len(auths) > 0, body)
	}
	if ans == nil {
		var err error
		if ans, err = s.Bridge.ProxyPrepare(ctx, route, router.Param(r, "providerId"), auth, len(auths) > 0, body); err != nil {
			return httpx.ErrDefer
		}
	}
	switch ans.Val("kind") {
	case "reply":
		status, ok1 := ans.Val("status").(float64)
		text, ok2 := ans.Val("body").(string)
		if !ok1 || !ok2 || status != math.Trunc(status) || status < 100 || status > 599 {
			return httpx.ErrDefer
		}
		httpx.Send(w, r, int(status), "application/json; charset=utf-8", []byte(text))
		return nil
	case "go":
	default:
		return httpx.ErrDefer
	}
	stream := jsonx.Truthy(ans.Val("stream"))
	c := &conv{ctx: ctx, svc: s}
	switch ans.Val("route") {
	case "responses":
		if route != "responses" {
			return httpx.ErrDefer
		}
		ro, ok := jsonx.AsObject(ans.Val("responseObject"))
		chat, ok2 := parseUpstream(ans.Val("chat"))
		if !ok || !ok2 || s.Fetch.Preflight(ctx, true, chat.req) != nil {
			return httpx.ErrDefer
		}
		c.serveResponses(w, r, stream, ro, chat)
		return nil
	case "anthropic":
		if route != "anthropic" {
			return httpx.ErrDefer
		}
		a, ok := parseAnthropicPlan(ans)
		if !ok {
			return httpx.ErrDefer
		}
		if a.chat != nil && s.Fetch.Preflight(ctx, true, a.chat.req) != nil {
			return httpx.ErrDefer
		}
		if s.Fetch.Preflight(ctx, false, a.responses) != nil {
			return httpx.ErrDefer
		}
		c.serveAnthropic(w, r, stream, a)
		return nil
	case "google":
		if route != "anthropic" {
			return httpx.ErrDefer
		}
		model, ok := ans.Val("model").(string)
		up, ok2 := parseUpstream(ans.Val("request"))
		if !ok || !ok2 || s.Fetch.Preflight(ctx, true, up.req) != nil {
			return httpx.ErrDefer
		}
		c.serveGoogle(w, r, stream, model, up.req)
		return nil
	}
	return httpx.ErrDefer
}

// anthropicPlan is prepare's answer for an Anthropic route.
type anthropicPlan struct {
	model     any
	modelName string
	baseURL   string
	cached    string
	chat      *upstream // nil when the model is cached as "responses"
	responses providers.StreamRequest
}

func parseAnthropicPlan(ans *jsonx.Object) (*anthropicPlan, bool) {
	a := &anthropicPlan{model: ans.Val("model")}
	name, ok1 := a.model.(string)
	base, ok2 := ans.Val("baseUrl").(string)
	if !ok1 || !ok2 {
		return nil, false
	}
	a.modelName, a.baseURL = name, base
	switch v := ans.Val("cachedApiType").(type) {
	case nil:
	case string:
		a.cached = v
	default:
		return nil, false
	}
	if v, ok := ans.Get("chat"); ok {
		up, ok := parseUpstream(v)
		if !ok {
			return nil, false
		}
		a.chat = up
	}
	if (a.chat == nil) != (a.cached == "responses") {
		return nil, false
	}
	up, ok := parseUpstream(ans.Val("responses"))
	if !ok {
		return nil, false
	}
	a.responses = up.req
	return a, true
}

// sse is an event-stream answer: headers sent at once, each write flushed.
type sse struct {
	w http.ResponseWriter
	f *http.ResponseController
}

func startSSE(w http.ResponseWriter) *sse {
	h := w.Header()
	httpx.Common(h)
	h.Set("Content-Type", "text/event-stream")
	h.Set("Connection", "keep-alive")
	h.Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	s := &sse{w: w, f: http.NewResponseController(w)}
	_ = s.f.Flush()
	return s
}

func (s *sse) write(text string) {
	_, _ = s.w.Write([]byte(text))
	_ = s.f.Flush()
}

func (c *conv) serveResponses(w http.ResponseWriter, r *http.Request, stream bool, ro *jsonx.Object, chat *upstream) {
	if stream {
		out := startSSE(w)
		run := &responsesRun{c: c, ro: ro, emit: func(ev *jsonx.Object) {
			out.write("data: " + string(jsonx.Marshal(ev)) + "\n\n")
		}}
		run.run(chat)
		return
	}
	run := &responsesRun{c: c, ro: ro, emit: func(ev *jsonx.Object) {
		if t := ev.Val("type"); t == "response.completed" || t == "response.failed" {
			httpx.JSON(w, r, http.StatusOK, ev.Val("response"))
		}
	}}
	run.run(chat)
}

func anthropicError(err error) *jsonx.Object {
	return obj("type", "error", "error", obj("type", "api_error", "message", err.Error()))
}

// apiType records what the request learned about the model (Node's cache).
func (c *conv) apiType(a *anthropicPlan, typ string) {
	c.svc.markAPIType(a.baseURL, a.modelName, typ)
	if c.svc.NodeIdle != nil && c.svc.NodeIdle() {
		return
	}
	_ = c.svc.Bridge.ProxyAPIType(context.WithoutCancel(c.ctx), a.baseURL, a.modelName, typ)
}

// serveAnthropic is serveAnthropicApiRequest past its validation.
func (c *conv) serveAnthropic(w http.ResponseWriter, r *http.Request, stream bool, a *anthropicPlan) {
	if stream {
		out := startSSE(w)
		emit := func(ev *jsonx.Object) {
			t, _ := ev.Val("type").(string)
			out.write("event: " + t + "\n")
			out.write("data: " + string(jsonx.Marshal(ev)) + "\n\n")
		}
		fail := func(err error) { emit(anthropicError(err)) }
		if a.chat == nil {
			if err := c.anthropicResponsesStream(a.model, a.responses, emit); err != nil {
				fail(err)
			}
			return
		}
		err := c.anthropicChatStream(a.model, a.chat, emit)
		switch {
		case err == nil:
			c.apiType(a, "chat")
		case isNotChatModelError(err):
			c.apiType(a, "responses")
			if err := c.anthropicResponsesStream(a.model, a.responses, emit); err != nil {
				fail(err)
			}
		default:
			fail(err)
		}
		return
	}
	reply := func(msg *jsonx.Object, err error) {
		if err != nil {
			httpx.JSON(w, r, http.StatusInternalServerError, anthropicError(err))
			return
		}
		httpx.JSON(w, r, http.StatusOK, msg)
	}
	if a.chat == nil {
		reply(c.anthropicResponsesNonStream(a.model, a.responses))
		return
	}
	msg, err := c.anthropicChatNonStream(a.model, a.chat)
	switch {
	case err == nil:
		c.apiType(a, "chat")
		reply(msg, nil)
	case isNotChatModelError(err):
		c.apiType(a, "responses")
		reply(c.anthropicResponsesNonStream(a.model, a.responses))
	default:
		reply(nil, err)
	}
}
