package herdr

import "time"

// ChatBusy: the chat, read from the agent's own session file, has it at
// work on its next step with no call of its waiting. Then nothing on its
// screen is a question for the person, whatever a reading of the screen
// says, or an Alma that read it (agy shows the message sent last above its
// input box, "esc to cancel" under it: it read as a choice, X: @Orz_C).
// A question or a leave to run something is a call the agent made, written
// before it waits: Claude Code's tool_use, Codex's function_call, agy's
// response with its tool_calls.
//
// The newest item says: the person's message, thinking, or a call that has
// its result → at work. A call still waiting, an answer (the turn may be
// over: an agent's own dialogs come up then), or nothing → it may ask.
// A notice (an interruption, a slash command's output, an error) may have
// ended the turn: it may ask. Echoes the chat put in itself don't count,
// and neither does a chat untouched for long: it may not be the
// conversation on screen.
// As the server's transcriptBusy (electron/herdr/core-status.ts).
func ChatBusy(items []ChatItem, now time.Time) bool {
	for i := len(items) - 1; i >= 0; i-- {
		it := &items[i]
		if it.OnTerminal {
			continue
		}
		if it.Time.IsZero() || now.Sub(it.Time) > chatBusyStale {
			return false
		}
		switch it.Kind {
		case KindUser, KindThinking:
			return true
		case KindTool:
			return it.Tool != nil && it.Tool.Done
		}
		return false
	}
	return false
}

// chatBusyStale is how long a chat untouched still says (ChatBusy).
const chatBusyStale = 10 * time.Minute

// ChatBusyFor is how long after now ChatBusy's answer may change by the
// clock alone, the newest item it reads growing too old; 0 when it won't.
// A view that shows the chat at work asks to be built again then.
func ChatBusyFor(items []ChatItem, now time.Time) time.Duration {
	for i := len(items) - 1; i >= 0; i-- {
		it := &items[i]
		if it.OnTerminal {
			continue
		}
		if it.Time.IsZero() {
			return 0
		}
		if d := it.Time.Add(chatBusyStale).Sub(now); d >= 0 {
			return d + 5*time.Millisecond
		}
		return 0
	}
	return 0
}
