/**
 * Token Counter Service
 *
 * Estimates token counts for messages to determine when context compaction is needed.
 * Uses character-based estimation for speed, with adjustments for different languages.
 */

import type { UIMessage } from 'ai';

// Average characters per token for different content types
const CHARS_PER_TOKEN_ENGLISH = 4;
const CHARS_PER_TOKEN_CJK = 2;

// Regex to detect CJK characters (Chinese, Japanese, Korean)
const CJK_REGEX = /[\u4e00-\u9fff\u3400-\u4dbf\u3040-\u309f\u30a0-\u30ff\uac00-\ud7af]/g;

/**
 * Estimate token count from text using character-based heuristics.
 * This is a fast approximation - actual token counts may vary by model.
 */
export function estimateTokensFromText(text: string): number {
    if (!text) return 0;

    // Count CJK characters
    const cjkMatches = text.match(CJK_REGEX);
    const cjkCharCount = cjkMatches ? cjkMatches.length : 0;

    // Non-CJK character count
    const nonCjkCharCount = text.length - cjkCharCount;

    // Estimate tokens
    const cjkTokens = Math.ceil(cjkCharCount / CHARS_PER_TOKEN_CJK);
    const nonCjkTokens = Math.ceil(nonCjkCharCount / CHARS_PER_TOKEN_ENGLISH);

    return cjkTokens + nonCjkTokens;
}

/**
 * Extract text content from a UIMessage part
 * Uses type-safe access with fallbacks for different part types
 */
function extractTextFromPart(part: UIMessage['parts'][number]): string {
    if (!part) return '';

    // Use type-safe access with any casting for complex union types
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    const partAny = part as any;

    if (part.type === 'text') {
        return partAny.text || '';
    }

    if (part.type === 'reasoning') {
        // Reasoning parts have different structures in different SDK versions
        return partAny.reasoning || partAny.text || '';
    }

    // Handle tool-related parts (tool-invocation, tool-result, etc.)
    if (part.type.startsWith('tool-')) {
        const toolCallId = partAny.toolCallId || partAny.toolInvocationId || '';
        const toolName = partAny.toolName || '';
        const args = partAny.args || partAny.input || {};
        const result = partAny.result || partAny.output || '';

        if (part.type.includes('result')) {
            const resultText = typeof result === 'string' ? result : JSON.stringify(result);
            return `${toolCallId} ${resultText}`.substring(0, 500); // Truncate long results
        }

        const argsText = typeof args === 'string' ? args : JSON.stringify(args);
        return `${toolCallId} ${toolName} ${argsText}`;
    }

    if (part.type === 'file') {
        // Files contribute to token count via their data
        const fileData = partAny.file || partAny.data || '';
        const dataLength = typeof fileData === 'string' ? fileData.length : 0;
        // Return a marker string of approximate length for estimation
        return 'F'.repeat(Math.ceil(dataLength / 4));
    }

    // Handle source parts
    if (part.type.startsWith('source')) {
        const source = partAny.source || {};
        return source.title || source.url || '';
    }

    return '';
}

/**
 * Estimate token count for a single UIMessage
 */
export function estimateMessageTokens(message: UIMessage): number {
    if (!message.parts || !Array.isArray(message.parts)) {
        return 0;
    }

    let totalText = '';
    for (const part of message.parts) {
        totalText += extractTextFromPart(part) + ' ';
    }

    // Add some overhead for message structure (role, id, etc.)
    const structureOverhead = 10;

    return estimateTokensFromText(totalText) + structureOverhead;
}

/**
 * Estimate total token count for an array of UIMessages
 */
export function estimateMessagesTokens(messages: UIMessage[]): number {
    if (!messages || messages.length === 0) {
        return 0;
    }

    let total = 0;
    for (const message of messages) {
        total += estimateMessageTokens(message);
    }

    return total;
}

/**
 * Estimate token count for system prompt and messages combined
 */
export function estimateTotalContextTokens(systemPrompt: string, messages: UIMessage[]): number {
    const systemTokens = estimateTokensFromText(systemPrompt);
    const messagesTokens = estimateMessagesTokens(messages);

    // Add overhead for conversation structure
    const conversationOverhead = 50;

    return systemTokens + messagesTokens + conversationOverhead;
}

/**
 * Calculate what percentage of context window is used
 */
export function calculateContextUsagePercent(systemPrompt: string, messages: UIMessage[], contextWindow: number): number {
    if (contextWindow <= 0) return 0;

    const totalTokens = estimateTotalContextTokens(systemPrompt, messages);
    return Math.min(100, (totalTokens / contextWindow) * 100);
}

/**
 * Determine if context compaction is needed based on threshold
 */
export function shouldCompact(systemPrompt: string, messages: UIMessage[], contextWindow: number, thresholdPercent: number): boolean {
    if (contextWindow <= 0 || messages.length === 0) {
        return false;
    }

    const usagePercent = calculateContextUsagePercent(systemPrompt, messages, contextWindow);
    return usagePercent >= thresholdPercent;
}

/**
 * Get token count breakdown for debugging/display
 */
export interface TokenCountBreakdown {
    systemPromptTokens: number;
    messagesTokens: number;
    totalTokens: number;
    contextWindow: number;
    usagePercent: number;
    messageBreakdown: Array<{
        id: string;
        role: string;
        tokens: number;
    }>;
}

export function getTokenCountBreakdown(systemPrompt: string, messages: UIMessage[], contextWindow: number): TokenCountBreakdown {
    const systemPromptTokens = estimateTokensFromText(systemPrompt);

    const messageBreakdown = messages.map(msg => ({
        id: msg.id,
        role: msg.role,
        tokens: estimateMessageTokens(msg),
    }));

    const messagesTokens = messageBreakdown.reduce((sum, m) => sum + m.tokens, 0);
    const totalTokens = systemPromptTokens + messagesTokens + 50; // +50 for overhead

    return {
        systemPromptTokens,
        messagesTokens,
        totalTokens,
        contextWindow,
        usagePercent: contextWindow > 0 ? (totalTokens / contextWindow) * 100 : 0,
        messageBreakdown,
    };
}
