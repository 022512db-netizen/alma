/**
 * Server-authoritative routing for an inbound user turn.
 *
 * Invariant: a user message must NEVER start a generation that races one
 * already running on the same thread. Two concurrent generations write to one
 * message tree, and the older one keeps streaming into the PREVIOUS assistant
 * bubble while the new one spins up — the reported "the reply to my message
 * continued in the message above" bug.
 *
 * The client is supposed to steer/queue while generating, but its
 * `localIsLoading` can lag the server's `isGenerating` (auto-continue step
 * boundaries, retryable-error retries, a just-finished tool making the message
 * look done). In that stale-false window the client sends a plain
 * `generate_response` mid-turn. So the SERVER, not the client, must be the one
 * that guarantees the invariant: fold such a message into the running turn
 * (steer) instead of racing it.
 *
 * Retries/edits (`retryOfMessageId` / `replaceMessageId`) legitimately branch
 * the tree and must be exempt — they are only issued against a settled message.
 */
export function shouldAttemptSteerFold(input: { hasUserMessage: boolean; retryOfMessageId?: string | null; replaceMessageId?: string | null }): boolean {
    return input.hasUserMessage && !input.retryOfMessageId && !input.replaceMessageId;
}
