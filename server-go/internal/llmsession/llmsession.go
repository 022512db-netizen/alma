// Package llmsession is electron/llm-session.ts: the chat a background model
// call belongs to, carried in its context, so the call names that chat as
// x-session-id. Gateways that group calls by session (Magpie) otherwise list
// each side call under an anonymous id of its own ("magpie-4a…").
//
// It is a leaf package so the services that run a chat's side calls
// (crystal, time clues, thread briefs) can name the chat without importing
// toolgen.
package llmsession

import "context"

type key struct{}

// With is runInLlmSession: every model call made with the returned context
// names threadID as its x-session-id. An empty threadID leaves ctx as it is.
func With(ctx context.Context, threadID string) context.Context {
	if threadID == "" {
		return ctx
	}
	return context.WithValue(ctx, key{}, threadID)
}

// From is currentLlmSession: the chat ctx's calls belong to, else "".
func From(ctx context.Context) string {
	s, _ := ctx.Value(key{}).(string)
	return s
}
