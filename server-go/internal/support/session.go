package support

// The support sessions of electron/support/supportService.ts and the
// routes of support-api.ts that drive them: POST /api/support/session,
// DELETE /api/support/session/:id and POST /api/support/session/:id/message.
//
// Sessions live in memory, in the process that created them. Go creates a
// session unless the default model is one only Node can build (a plugin
// provider, a type Go has no client for): then the create defers and the
// session is Node's. A message or destroy for an id Go does not hold
// defers, so Node's own sessions keep working. Each session's rearview
// chain is marked through go-bridge(rearview-chain); Node's ledger stays
// the only line writer.
//
// Deviations: if the default model becomes Node-only after a Go session
// was created, its turns answer offline with reason model_failed. Node's
// catch around streamText is unreachable here: an upstream error is an
// error part and the text stream ends (a partial answer is kept as the
// turn, an empty one falls back to triage, as Node does for a stream that
// ends empty). Two messages sent at once to one session are serialized.

import (
	"context"
	"crypto/rand"
	"database/sql"
	_ "embed"
	"errors"
	"log"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/internal/embeddings"
	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/toolgen"
)

//go:embed pack.md
var pack string

const (
	sessionIdle   = 30 * time.Minute
	sweepEvery    = 5 * time.Minute
	maxTurns      = 60
	streamTimeout = 120 * time.Second
)

// Models builds a provider's model (toolgen.Service).
type Models interface {
	Model(ctx context.Context, providerID, modelID string, u toolgen.Usage) (provider.LanguageModel, error)
}

type session struct {
	turn     sync.Mutex // one turn at a time; guards messages
	messages []ai.ModelMessage
	// Under sessions.mu:
	lastActivity time.Time
	terminated   string
	hasTerm      bool
}

// utf16Len is a string's JS length.
func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		n++
		if r > 0xffff {
			n++
		}
	}
	return n
}

type sessions struct {
	mu      sync.Mutex
	m       map[string]*session
	sweeper sync.Once
}

func (s *Service) registerSessions(r *router.Registry) {
	r.Handle(http.MethodPost, "/api/support/session", Group, false, s.create)
	r.Handle(http.MethodDelete, "/api/support/session/:id", Group, false, s.destroyRoute)
	r.Handle(http.MethodPost, "/api/support/session/:id/message", Group, true, s.message)
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) chain(op, key, root, waypoint, mark string) {
	if s.Chain == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := s.Chain(ctx, op, key, root, waypoint, mark); err != nil {
		log.Printf("[support] rearview %s %s: %v", op, key, err)
	}
}

// resolveModel is server.ts's resolver: settings.chat.defaultModel, parsed,
// then getAIModelByProviderId; anything that throws there is no model.
// toolgen.ErrNode is a model only Node can build.
func (s *Service) resolveModel(ctx context.Context) (provider.LanguageModel, error) {
	db := s.DB()
	if db == nil {
		return nil, toolgen.ErrNode
	}
	var raw sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT settings_data FROM app_settings WHERE id = 'default'`).Scan(&raw); err != nil || !raw.Valid {
		return nil, nil
	}
	v, err := jsonx.Parse([]byte(raw.String))
	if err != nil {
		return nil, nil
	}
	chat, _ := jsonx.AsObject(v)
	if chat != nil {
		chat, _ = jsonx.AsObject(chat.Val("chat"))
	}
	if chat == nil {
		return nil, nil
	}
	ms, _ := chat.Val("defaultModel").(string)
	pid, mid, ok := embeddings.ParseModelString(ms)
	if !ok {
		return nil, nil
	}
	m, err := s.Models.Model(ctx, pid, mid, toolgen.Usage{})
	if errors.Is(err, toolgen.ErrNode) {
		return nil, err
	}
	if err != nil {
		return nil, nil
	}
	return m, nil
}

// newID is `sup_${Math.random().toString(36).slice(2, 12)}`.
func newID() string {
	const digits = "0123456789abcdefghijklmnopqrstuvwxyz"
	b := []byte("sup_")
	for range 10 {
		n, _ := rand.Int(rand.Reader, big.NewInt(36))
		b = append(b, digits[n.Int64()])
	}
	return string(b)
}

func (s *Service) create(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	if _, err := s.resolveModel(r.Context()); err != nil {
		return httpx.ErrDefer
	}
	s.sweeper.Do(func() { go s.sweep() })
	id := newID()
	s.mu.Lock()
	if s.m == nil {
		s.m = map[string]*session{}
	}
	s.m[id] = &session{lastActivity: s.now()}
	s.mu.Unlock()
	s.chain("begin", "support:"+id, "support", "", "")
	o := jsonx.NewObject()
	o.Set("id", id)
	httpx.JSON(w, r, http.StatusOK, o)
	return nil
}

func (s *Service) sweep() {
	t := time.NewTicker(sweepEvery)
	defer t.Stop()
	for range t.C {
		s.sweepIdle()
	}
}

// sweepIdle destroys the sessions idle for more than 30 minutes.
func (s *Service) sweepIdle() {
	now := s.now()
	s.mu.Lock()
	var idle []string
	for id, ss := range s.m {
		if now.Sub(ss.lastActivity) > sessionIdle {
			idle = append(idle, id)
		}
	}
	s.mu.Unlock()
	for _, id := range idle {
		s.destroy(id)
	}
}

func (s *Service) get(id string) *session {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.m[id]
}

// destroy is supportService.destroy; false when Go does not hold the id.
func (s *Service) destroy(id string) bool {
	s.mu.Lock()
	ss := s.m[id]
	delete(s.m, id)
	term := ss != nil && ss.hasTerm
	s.mu.Unlock()
	if ss == nil {
		return false
	}
	mark := "✓"
	if term {
		mark = "!"
	}
	s.chain("end", "support:"+id, "", "", mark)
	return true
}

func (s *Service) destroyRoute(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	if !s.destroy(router.Param(r, "id")) {
		return httpx.ErrDefer
	}
	o := jsonx.NewObject()
	o.Set("destroyed", true)
	httpx.JSON(w, r, http.StatusOK, o)
	return nil
}

func flagsJSON(flags []Flag) []any {
	out := make([]any, len(flags))
	for i, f := range flags {
		o := jsonx.NewObject()
		o.Set("severity", f.Severity)
		o.Set("rule", f.Rule)
		o.Set("reason", f.Reason)
		out[i] = o
	}
	return out
}

// screenOutbound is screenOutbound: the shape checks and the user's own
// provider keys (getAllProviders: newest first).
func (s *Service) screenOutbound(ctx context.Context, text string) []Flag {
	flags := screenOutboundShapes(text)
	db := s.DB()
	if db == nil {
		return flags
	}
	rows, err := db.QueryContext(ctx, `SELECT name, api_key FROM providers ORDER BY created_at DESC`)
	if err != nil {
		return flags
	}
	defer rows.Close()
	for rows.Next() {
		var name, key sql.NullString
		if rows.Scan(&name, &key) != nil {
			continue
		}
		if utf16Len(key.String) >= 8 && strings.Contains(text, key.String) {
			flags = append(flags, Flag{"terminate", "own_api_key", "内容中包含你配置的 Provider「" + name.String + "」的 API Key — 已阻止发送，请删除后重试"})
		}
	}
	return flags
}

func (s *Service) message(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	b, ok := httpx.JSONBody(r, body, over)
	if !ok {
		return httpx.ErrDefer
	}
	id := router.Param(r, "id")
	ss := s.get(id)
	if ss == nil {
		return httpx.ErrDefer
	}
	text, _ := b.Val("text").(string)
	if jsonx.TrimJS(text) == "" {
		httpx.Error(w, r, http.StatusBadRequest, "text is required")
		return nil
	}
	outFlags := s.screenOutbound(r.Context(), text)
	var blocked []Flag
	for _, f := range outFlags {
		if f.Severity == "terminate" {
			blocked = append(blocked, f)
		}
	}
	if len(blocked) > 0 {
		o := jsonx.NewObject()
		o.Set("error", "blocked_by_defense")
		o.Set("flags", flagsJSON(blocked))
		httpx.JSON(w, r, http.StatusUnprocessableEntity, o)
		return nil
	}
	model, merr := s.resolveModel(r.Context())

	h := w.Header()
	httpx.Common(h)
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)
	fl, _ := w.(http.Flusher)
	send := func(o *jsonx.Object) {
		if _, err := w.Write(append(append([]byte("data: "), jsonx.Marshal(o)...), '\n', '\n')); err == nil && fl != nil {
			fl.Flush()
		}
	}
	if len(outFlags) > 0 {
		o := jsonx.NewObject()
		o.Set("type", "outbound_flags")
		o.Set("flags", flagsJSON(outFlags))
		send(o)
	}
	if err := s.chat(context.WithoutCancel(r.Context()), id, ss, text, model, merr != nil, send); err != nil {
		o := jsonx.NewObject()
		o.Set("type", "error")
		o.Set("message", err.Error())
		send(o)
	}
	return nil
}

func event(typ string, kv ...any) *jsonx.Object {
	o := jsonx.NewObject()
	o.Set("type", typ)
	for i := 0; i+1 < len(kv); i += 2 {
		o.Set(kv[i].(string), kv[i+1])
	}
	return o
}

// chat is supportService.chat: one tool-less support turn.
func (s *Service) chat(ctx context.Context, id string, ss *session, userText string, model provider.LanguageModel, modelFailed bool, send func(*jsonx.Object)) error {
	ss.turn.Lock()
	defer ss.turn.Unlock()
	if s.get(id) != ss {
		return errors.New("support session not found (it may have expired — sessions are ephemeral)")
	}
	s.mu.Lock()
	term, reason := ss.hasTerm, ss.terminated
	s.mu.Unlock()
	if term {
		return errors.New("session terminated by defense layer: " + reason)
	}
	if len(ss.messages)/2 >= maxTurns {
		return errors.New("session turn limit reached — please start a new session")
	}
	s.mu.Lock()
	ss.lastActivity = s.now()
	s.mu.Unlock()
	ss.messages = append(ss.messages, ai.UserMessage(userText))
	s.chain("visit", "support:"+id, "", "provider", "✓")

	full := ""
	announced := false
	switch {
	case model != nil:
		cctx, cancel := context.WithTimeout(ctx, streamTimeout)
		msgs := append([]ai.ModelMessage(nil), ss.messages...)
		// ZERO tools. This absence is the security boundary.
		res := ai.StreamText(cctx, ai.StreamTextOptions{Model: model, PromptOptions: ai.PromptOptions{System: ai.InstructionsText(pack), Messages: msgs}, Internal: s.Internal})
		for d := range res.TextStream() {
			full += d
			send(event("delta", "text", d))
		}
		res.Wait()
		cancel()
	case modelFailed:
		send(event("mode", "mode", "offline", "reason", "model_failed"))
		announced = true
	default:
		send(event("mode", "mode", "offline", "reason", "no_model"))
		announced = true
	}
	if full == "" {
		if !announced {
			send(event("mode", "mode", "offline", "reason", "model_failed"))
		}
		_, full = triageReply(userText)
		send(event("delta", "text", full))
	}
	ss.messages = append(ss.messages, ai.AssistantMessage(full))

	flags := screenInbound(full)
	if len(flags) > 0 {
		send(event("flags", "flags", flagsJSON(flags)))
	}
	s.mu.Lock()
	for _, f := range flags {
		if f.Severity == "terminate" {
			ss.terminated, ss.hasTerm = f.Reason, true
			break
		}
	}
	var done any
	if ss.hasTerm {
		done = ss.terminated
	}
	s.mu.Unlock()
	send(event("done", "terminated", done))
	return nil
}
