package app

// fa1Standalone is isStandaloneToolPart (ChatMessageCard.tsx) on a raw
// tool name: exactly "Task", isAttemptCompletionToolName ("AttemptCompletion"
// or a namespaced …:AttemptCompletion / ….AttemptCompletion), a registered
// generative UI component, or normalizeToolName's ask_user_question (its
// aliases, case-insensitively).
func fa1Standalone(n string) bool {
	if n == "Task" || msgIsCompletion(n) { // msgIsCompletion: the card this part draws
		return true
	}
	return bpgIsTool(n) || w6IsAskQuestion(n)
}
