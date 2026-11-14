package turns

import (
	"context"
	"errors"
	"strings"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/internal/acpsession"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// B102: ACP turns. streamTurn's isAcpProvider differences: the agent is a
// thread's ACP session (acphost.Host), the history replay is bounded, the
// call is one step (the agent runs its own tool loop), snapshots come from
// processACPFullStream, a denied tool does not pause the inactivity timer,
// steering folds without the response messages, and a permission denial
// auto-continues in a new bubble instead of the same-bubble auto-continue.

// maxACPDenialContinuations is MAX_ACP_DENIAL_CONTINUATIONS.
const maxACPDenialContinuations = 3

// ACPHost runs ACP turns' agents (*acphost.Host).
type ACPHost interface {
	// Model is the thread's agent model, its hooks wired and the selected
	// model pushed; ctx carries the turn (acpsession.WithTurn).
	Model(ctx context.Context, p *nodebridge.TurnPrepareResponse, tools *ai.ToolSet) (provider.LanguageModel, error)
	// StreamDeps are processACPFullStream's lookups.
	StreamDeps(onError func(error)) acpsession.StreamDeps
	// Denied: the tool call was denied in the thread.
	Denied(threadID, toolCallID string) bool
	// TakeDenial reports and clears the thread's permission denial.
	TakeDenial(threadID string) bool
	// ClearDenial forgets the thread's denied state.
	ClearDenial(threadID string)
	// SetTimerReset binds the thread's inactivity-timer reset (nil unbinds).
	SetTimerReset(threadID string, reset func())
}

// ACPBridge is the Node side of an ACP turn's continuation
// (*nodebridge.Client).
type ACPBridge interface {
	TurnACPContinue(ctx context.Context, turnID string) (*nodebridge.TurnACPContinueResponse, error)
}

// toolPausedExcept is shouldPauseTimer for ACP: a tool part waiting on its
// result pauses the timer unless its call was denied.
func toolPausedExcept(parts []ai.UIMessagePart, denied func(toolCallID string) bool) bool {
	for _, p := range parts {
		if strings.HasPrefix(p.Type, "tool-") && p.State == ai.ToolStateInputAvailable && !denied(p.ToolCallID) {
			return true
		}
	}
	return false
}

// resetWatchdog is generationTimerResetRefs' current(): the live
// iteration's inactivity timer starts over.
func (t *turn) resetWatchdog() {
	t.mu.Lock()
	wd := t.wd
	t.mu.Unlock()
	if wd != nil {
		wd.reset()
	}
}

// acpContinue has Node save the 'continue' user message and retarget the
// turn's assistant row to the next bubble.
func (t *turn) acpContinue() (*nodebridge.TurnACPContinueResponse, error) {
	b, ok := t.r.Bridge.(ACPBridge)
	if !ok {
		return nil, errors.New("bridge has no ACP continuation")
	}
	ctx, cancel := context.WithTimeout(context.Background(), bridgeCallTimeout)
	defer cancel()
	return b.TurnACPContinue(ctx, t.p.TurnID)
}
