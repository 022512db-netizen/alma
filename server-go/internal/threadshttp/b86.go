package threadshttp

// B86: the personal agent's ackReaction setting accepts what a reaction
// accepts (shared/lib/messageReactions.ts isValidReactionEmoji).

// ValidReactionEmoji is isValidReactionEmoji over a string.
func ValidReactionEmoji(s string) bool {
	_, ok := validReactionEmoji(s)
	return ok
}
