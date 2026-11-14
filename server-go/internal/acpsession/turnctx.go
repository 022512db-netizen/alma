package acpsession

import "context"

// toolHooksContext's per-turn identity: the Alma thread and the assistant
// row the prompt runs for. A Go turn puts it on the context its stream (and
// so Model.DoStream and Prompt) runs under; ManagerDeps.TurnContext reads it.

type turnCtxKey struct{}

type turnIdentity struct{ threadID, messageID string }

// WithTurn returns ctx carrying the turn's thread and assistant message id.
func WithTurn(ctx context.Context, threadID, messageID string) context.Context {
	return context.WithValue(ctx, turnCtxKey{}, turnIdentity{threadID, messageID})
}

// TurnFromContext is WithTurn's identity ("", "" when none).
func TurnFromContext(ctx context.Context) (threadID, messageID string) {
	if ctx == nil {
		return "", ""
	}
	id, _ := ctx.Value(turnCtxKey{}).(turnIdentity)
	return id.threadID, id.messageID
}
