package herdr

// Retry and Edit on a sent message, as Alma's own chat has them: the
// conversation goes back to before the message (Rewind, conversation
// only: the code stays as it is), and the message, as it was or as
// changed, goes to the agent again once it is back.

import (
	"context"
	"errors"
	"strings"
	"time"
)

// RewindError is a host's rewind refusal: its code, and the sentence for it.
type RewindError struct{ Code, Msg string }

func (e *RewindError) Error() string { return e.Msg }

// RewindBusy tells the refusal of a rewind while the agent works.
func RewindBusy(err error) bool {
	var re *RewindError
	return errors.As(err, &re) && re.Code == "agent_busy"
}

// AgentNotReady tells agent.prompt's answer from an agent still starting.
func AgentNotReady(err error) bool {
	var ae *ChatAgentError
	if !errors.As(err, &ae) {
		return false
	}
	return ae.Code == "agent_not_ready" || (ae.Code == "unavailable" || ae.Code == "") && strings.Contains(ae.Msg, "still starting")
}

// ResendWait is how long a resend waits for a stopped agent to settle,
// and for the reopened one to take a message.
var ResendWait = 15 * time.Second

// StopLooks is when, after an Esc, StopTurn looks whether the agent is
// still at work.
var StopLooks = []time.Duration{2500 * time.Millisecond, 2500 * time.Millisecond}

// StopTurn stops the agent's turn (Esc). The first Esc may go to something
// else on the screen (an open menu, vim's insert mode), so an agent whose
// screen still shows it at work gets it again. The error is the first
// one's: it never reached the computer.
func (b *ChatBackend) StopTurn(ctx context.Context, paneID string) error {
	if err := b.SendKeys(ctx, paneID, "esc"); err != nil {
		return err
	}
	for _, d := range StopLooks {
		if !resendSleep(ctx, d) {
			return nil
		}
		screen, err := b.Screen(ctx, paneID, false)
		if err != nil {
			return nil
		}
		if l := AgentStatusLineOf(screen); l == nil || !l.Live {
			return nil
		}
		_ = b.SendKeys(ctx, paneID, "esc")
	}
	return nil
}

// RewindForResend rewinds the conversation to before messageID. With
// stop, the agent is working: Esc stops it first, and the rewind is asked
// again while the host still sees it working.
func (b *ChatBackend) RewindForResend(ctx context.Context, paneID, messageID string, stop bool) (RewindResult, error) {
	if stop {
		_ = b.SendKeys(ctx, paneID, "esc")
	}
	deadline := time.Now().Add(ResendWait)
	for {
		res, err := b.Rewind(ctx, paneID, messageID, RewindConversation)
		if err == nil || !RewindBusy(err) || time.Now().After(deadline) {
			return res, err
		}
		if !resendSleep(ctx, 500*time.Millisecond) {
			return res, err
		}
	}
}

// PromptWhenReady is Prompt to an agent just reopened: asked again while
// it isn't ready to take one yet.
func (b *ChatBackend) PromptWhenReady(ctx context.Context, paneID, text string) error {
	deadline := time.Now().Add(ResendWait)
	for {
		err := b.Prompt(ctx, paneID, text)
		if err == nil || !AgentNotReady(err) || time.Now().After(deadline) {
			return err
		}
		if !resendSleep(ctx, 500*time.Millisecond) {
			return err
		}
	}
}

func resendSleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}
