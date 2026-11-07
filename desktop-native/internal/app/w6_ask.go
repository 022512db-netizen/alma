package app

import "strings"

// w6IsAskQuestion is normalizeToolName(n) === 'ask_user_question' for
// the registry's aliases (toolRegistry.ts): askuserquestion,
// ask-user-question and ask_followup_question, matched lowercased.
func w6IsAskQuestion(n string) bool {
	switch strings.ToLower(n) {
	case "ask_user_question", "askuserquestion", "ask-user-question", "ask_followup_question":
		return true
	}
	return false
}
