import type { ModelMessage } from 'ai';

/**
 * The prompt for the call that continues a turn after the user steered it.
 *
 * Normally the model's output so far goes in before the user's messages.
 * An ACP agent (Claude Code over ACP) is different: it runs its tools itself
 * and keeps the conversation in its own session, so its tool calls come back
 * with no tool results. Putting them before a user message made the AI SDK
 * refuse the prompt ("Tool results are missing for tool calls …", Discord:
 * ferock). The ACP session already has that output, so only the user's
 * messages are sent, as the ACP denial continuation does.
 */
export function steeredPrompt(current: ModelMessage[], response: ModelMessage[], steers: ModelMessage[], isAcp: boolean): ModelMessage[] {
    return isAcp ? [...current, ...steers] : [...current, ...response, ...steers];
}
