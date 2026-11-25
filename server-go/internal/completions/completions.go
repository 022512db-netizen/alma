// Package completions serves POST /api/chat/completions (server.ts
// chatCompletions), the OpenAI-compatible endpoint, for the requests the Go
// server can answer byte for byte (PLAN.md "B23 design"):
//
//   - Node's /__alma_go/completions/prepare validates and classifies the
//     request and runs chatCompletions' own message pipeline; anything it
//     does not hand over (tools, plugin providers, Gemini, non-text parts,
//     other provider types, validation errors) is deferred to Node's handler.
//   - Go builds the model as a turn's (turns.Runner.CompletionModel), calls
//     it through the AI SDK port and writes chatCompletions' chunks.
//
// Like Node's handler, a client that goes away does not abort the upstream
// call: the stream is read to its end (writes to the closed socket fail
// silently), so a Go-served completion costs what a Node-served one does.
package completions

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/router"
)

// Group is the route group's kill-switch name.
const Group = "chat-completions"

// Bridge is the Node side (*nodebridge.Client).
type Bridge interface {
	CompletionsPrepare(ctx context.Context, body json.RawMessage) (*nodebridge.CompletionsPrepareResponse, error)
	CompletionsPersistImage(ctx context.Context, base64, mediaType string) (string, error)
}

// ModelFunc builds the model (turns.Runner.CompletionModel).
type ModelFunc func(providerID, modelID string, prov *nodebridge.TurnProvider, persist func(base64, mediaType string) string) (provider.LanguageModel, error)

// Service serves the group.
type Service struct {
	Bridge Bridge
	Model  ModelFunc
	// Now defaults to time.Now (tests pin it).
	Now func() time.Time
	// Internal is passed to the AI SDK calls (tests).
	Internal ai.Internal
	// IdlePrepare answers for Node's prepare while the lazy Node child is
	// idle (G23); ok=false asks Node.
	IdlePrepare func(ctx context.Context, body []byte) (prep *nodebridge.CompletionsPrepareResponse, ok bool)
}

// Register adds the route.
func Register(r *router.Registry, s *Service) {
	r.Handle(http.MethodPost, "/api/chat/completions", Group, true, s.handle)
}

const bridgeTimeout = 30 * time.Second

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) handle(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	if s.Bridge == nil || s.Model == nil {
		return httpx.ErrDefer
	}
	// express.json's body; anything else (another content type, too large,
	// invalid) is Node's to answer.
	if _, ok := httpx.JSONBody(r, body, over); !ok {
		return httpx.ErrDefer
	}
	var prep *nodebridge.CompletionsPrepareResponse
	var err error
	idle := false
	if s.IdlePrepare != nil {
		prep, idle = s.IdlePrepare(r.Context(), body)
	}
	if !idle {
		ctx, cancel := context.WithTimeout(r.Context(), bridgeTimeout)
		prep, err = s.Bridge.CompletionsPrepare(ctx, json.RawMessage(body))
		cancel()
	}
	if err != nil || prep == nil || prep.Kind != "go" {
		if err != nil {
			log.Printf("[completions] prepare failed, Node serves the request: %v", err)
		}
		return httpx.ErrDefer
	}
	var msgs []ai.ModelMessage
	if err := json.Unmarshal(prep.ModelMessages, &msgs); err != nil {
		log.Printf("[completions] bad modelMessages, Node serves the request: %v", err)
		return httpx.ErrDefer
	}
	model, err := s.Model(prep.ProviderID, prep.ModelID, prep.Provider, s.persist)
	if err != nil {
		log.Printf("[completions] model %s:%s: %v; Node serves the request", prep.ProviderID, prep.ModelID, err)
		return httpx.ErrDefer
	}
	// Node's handler does not tie the upstream call to the client socket.
	upstream := context.WithoutCancel(r.Context())
	prompt := ai.PromptOptions{Messages: msgs, AllowSystemInMessages: true}
	log.Printf("[completions] %s:%s served in Go (stream=%v)", prep.ProviderID, prep.ModelID, prep.Stream)
	if prep.Stream {
		s.stream(w, upstream, model, prompt, prep.ModelID)
	} else {
		s.generate(w, r, upstream, model, prompt, prep.ModelID)
	}
	return nil
}

// persist is getHostedProviderToolMiddleware's persistImage.
func (s *Service) persist(b64, mediaType string) string {
	ctx, cancel := context.WithTimeout(context.Background(), bridgeTimeout)
	defer cancel()
	url, err := s.Bridge.CompletionsPersistImage(ctx, b64, mediaType)
	if err != nil {
		log.Printf("[completions] persisting a hosted image failed: %v", err)
		return ""
	}
	return url
}

func (s *Service) chunk(id, modelID string, delta *jsonx.Object, finish any) []byte {
	choice := jsonx.NewObject()
	choice.Set("index", 0)
	choice.Set("delta", delta)
	choice.Set("finish_reason", finish)
	o := jsonx.NewObject()
	o.Set("id", id)
	o.Set("object", "chat.completion.chunk")
	o.Set("created", s.now().Unix())
	o.Set("model", modelID)
	o.Set("choices", []any{choice})
	return append(append([]byte("data: "), jsonx.Marshal(o)...), '\n', '\n')
}

// stream is chatCompletions' `if (stream)` branch after res.writeHead.
func (s *Service) stream(w http.ResponseWriter, ctx context.Context, model provider.LanguageModel, prompt ai.PromptOptions, modelID string) {
	h := w.Header()
	httpx.Common(h)
	h.Set("Content-Type", "text/plain; charset=utf-8")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	h.Set("Access-Control-Allow-Headers", "Cache-Control")
	w.WriteHeader(http.StatusOK)
	fl, _ := w.(http.Flusher)
	write := func(b []byte) {
		if _, err := w.Write(b); err == nil && fl != nil {
			fl.Flush()
		}
	}
	if fl != nil {
		fl.Flush()
	}

	result := ai.StreamText(ctx, ai.StreamTextOptions{Model: model, PromptOptions: prompt, Internal: s.Internal})
	id := "chatcmpl-" + strconv.FormatInt(s.now().UnixMilli(), 10)
	role := jsonx.NewObject()
	role.Set("role", "assistant")
	role.Set("content", "")
	write(s.chunk(id, modelID, role, nil))
	// textStream: an upstream error is an error part, not a throw, so the
	// stream still ends with the stop chunk and [DONE] (streamText's onError logs it).
	for text := range result.TextStream() {
		d := jsonx.NewObject()
		d.Set("content", text)
		write(s.chunk(id, modelID, d, nil))
	}
	write(s.chunk(id, modelID, jsonx.NewObject(), "stop"))
	write([]byte("data: [DONE]\n\n"))
	result.Wait()
}

// generate is the non-streaming branch: res.json, or the 500 completion_error.
func (s *Service) generate(w http.ResponseWriter, r *http.Request, ctx context.Context, model provider.LanguageModel, prompt ai.PromptOptions, modelID string) {
	res, err := ai.GenerateText(ctx, ai.GenerateTextOptions{Model: model, PromptOptions: prompt, Internal: s.Internal})
	if err != nil {
		log.Printf("Completion error: %v", err)
		e := jsonx.NewObject()
		e.Set("message", err.Error())
		e.Set("type", "api_error")
		e.Set("code", "completion_error")
		o := jsonx.NewObject()
		o.Set("error", e)
		httpx.JSON(w, r, http.StatusInternalServerError, o)
		return
	}
	now := s.now()
	msg := jsonx.NewObject()
	msg.Set("role", "assistant")
	msg.Set("content", res.Text())
	choice := jsonx.NewObject()
	choice.Set("index", 0)
	choice.Set("message", msg)
	choice.Set("finish_reason", "stop")
	u := res.FinalStep().Usage
	usage := jsonx.NewObject()
	usage.Set("prompt_tokens", orMinusOne(u.InputTokens))
	usage.Set("completion_tokens", orMinusOne(u.OutputTokens))
	usage.Set("total_tokens", orMinusOne(u.TotalTokens))
	o := jsonx.NewObject()
	o.Set("id", "chatcmpl-"+strconv.FormatInt(now.UnixMilli(), 10))
	o.Set("object", "chat.completion")
	o.Set("created", now.Unix())
	o.Set("model", modelID)
	o.Set("choices", []any{choice})
	o.Set("usage", usage)
	httpx.JSON(w, r, http.StatusOK, o)
}

func orMinusOne(p *int) int {
	if p == nil {
		return -1
	}
	return *p
}
