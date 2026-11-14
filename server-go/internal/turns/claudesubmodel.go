package turns

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log"
	"net/http"

	"github.com/yetone/alma/server-go/ai/anthropic"
	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/ai/providerutils"
	"github.com/yetone/alma/server-go/internal/authbase"
	"github.com/yetone/alma/server-go/internal/claudesub"
)

// ClaudeSubAuth is the Go owner of the Claude subscription tokens and the
// Claude Code cloaking (*claudesub.Service).
type ClaudeSubAuth interface {
	TurnAccessToken(ctx context.Context) (string, error)
	Cloak(body *jsjson.Object, model, sessionKey string, streaming bool) (*jsjson.Object, []claudesub.Header)
}

const claudeSubBeta = "interleaved-thinking-2025-05-14,fine-grained-tool-streaming-2025-05-14"

// claudeSubFetch is getAIModel's claudeSubscriptionFetch: a fresh OAuth
// token, the body cloaked and its billing header signed over the final
// bytes, the cloaking headers over the SDK's and no x-api-key.
func claudeSubFetch(fetch providerutils.FetchFunc, auth ClaudeSubAuth, modelID, threadID string) providerutils.FetchFunc {
	if fetch == nil {
		fetch = providerutils.DefaultFetch
	}
	sessionKey := "alma-default"
	if threadID != "" {
		sessionKey = "thread-" + threadID
	}
	return func(r *http.Request) (*http.Response, error) {
		token, err := auth.TurnAccessToken(r.Context())
		if err != nil {
			return nil, err
		}
		r = r.Clone(r.Context())
		var cloakHeaders []claudesub.Header
		if r.Body != nil {
			raw, err := io.ReadAll(r.Body)
			r.Body.Close()
			if err != nil {
				return nil, err
			}
			body := raw
			obj := jsjson.NewObject()
			if err := obj.UnmarshalJSON(raw); err != nil {
				log.Printf("[ClaudeSubscription] Failed to apply cloaking, falling back to raw body: %v", err)
			} else {
				st, _ := obj.Get("stream")
				streaming := jsTruthy(st)
				reqModel := modelID
				if m, _ := obj.Get("model"); jsTruthy(m) {
					if ms, ok := m.(string); ok {
						reqModel = ms
					}
				}
				cloaked, h := auth.Cloak(obj, reqModel, sessionKey, streaming)
				if b, err := jsjson.Marshal(cloaked); err == nil {
					body = claudesub.SignCCH(b)
					cloakHeaders = h
				} else {
					log.Printf("[ClaudeSubscription] Failed to apply cloaking, falling back to raw body: %v", err)
				}
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
			r.ContentLength = int64(len(body))
			r.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(body)), nil }
		}
		for _, h := range cloakHeaders {
			r.Header.Set(h.Name, h.Value)
		}
		r.Header.Set("authorization", "Bearer "+token)
		r.Header.Del("x-api-key")
		return fetch(r)
	}
}

// claudeSubModel is getAIModel's 'claude-subscription' case.
func claudeSubModel(pr typedProvider, modelID string, fetch providerutils.FetchFunc) (provider.LanguageModel, error) {
	if pr.ClaudeSub == nil {
		return nil, errors.New("claude-subscription: the Go server does not own the subscription tokens")
	}
	empty := ""
	// The SDK's default base; a test mock under ALMA_TEST_AUTH_BASE.
	base := authbase.URL("https://api.anthropic.com/v1")
	ap, err := anthropic.New(anthropic.Settings{APIKey: &empty, BaseURL: &base, Fetch: claudeSubFetch(fetch, pr.ClaudeSub, modelID, pr.SessionID),
		Headers: map[string]string{"anthropic-beta": claudeSubBeta}})
	if err != nil {
		return nil, err
	}
	return ap.LanguageModel(modelID), nil
}
