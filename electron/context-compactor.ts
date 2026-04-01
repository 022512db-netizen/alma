/**
 * Context Compactor Service
 *
 * Provides conversation summarization for automatic context window management.
 * When the context approaches the model's limit, this service generates a
 * concise summary of older messages while preserving recent ones.
 */

import type { UIMessage, LanguageModel, ModelMessage } from 'ai';
import { generateText } from 'ai';
import { estimateTokensFromText, estimateMessagesTokens } from './token-counter';

/**
 * System prompt for generating conversation summaries
 */
const COMPACTION_SYSTEM_PROMPT = `You are a conversation summarizer. Your task is to create a concise summary of the conversation history that preserves all essential context for continuing the conversation.

Requirements:
1. Preserve key decisions, code changes, file modifications, and important context
2. Keep track of any ongoing tasks, objectives, or goals
3. Note any important user preferences, constraints, or requirements mentioned
4. Include specific technical details: file names, function names, variable names, error messages, paths
5. Summarize tool call results - focus on what was accomplished, not the raw output
6. Be concise but comprehensive - this summary will replace the original messages
7. DO NOT preserve transient error states as facts (e.g. "API key is invalid", "service is down"). These are temporary and should NOT be carried forward. Only preserve the resolution if the error was actually fixed.

Format your summary as structured markdown:

## Conversation Summary

### Objective
[What the user is trying to accomplish - be specific]

### Progress
[What has been done so far - include specific files changed, features implemented, bugs fixed]

### Key Details
[Important technical details that may be referenced later:
- File paths and names
- Function/class names
- Configuration values
- Error messages encountered and their resolutions
- Important decisions made and why]

### Context
[Any other relevant context like user preferences, constraints, or background information]

### Pending
[Any unfinished tasks, open questions, or next steps if applicable]

IMPORTANT: Your summary should be complete enough that someone reading only the summary (without the original messages) would have all the context needed to continue the conversation effectively.`;

const CONTEXT_BLOCK_REGEX = /<(context_from_earlier_conversation|context_summary)>\s*([\s\S]*?)\s*<\/\1>/gi;
const MAX_SUMMARY_INPUT_TEXT_LENGTH = 4000;
const MAX_CONTINUATION_OBJECTIVE_LENGTH = 1200;

function normalizeTextForCompaction(text: string): string {
    let normalized = text.trim();
    if (!normalized) {
        return '';
    }

    // Avoid recursive growth when compacting already-compacted context blocks.
    normalized = normalized.replace(CONTEXT_BLOCK_REGEX, (_match, _tag, inner) => (inner || '').trim());

    if (normalized.length > MAX_SUMMARY_INPUT_TEXT_LENGTH) {
        normalized = `${normalized.slice(0, MAX_SUMMARY_INPUT_TEXT_LENGTH)}\n...[truncated for compaction]`;
    }

    return normalized;
}

function extractTextFromModelContent(content: ModelMessage['content']): string {
    const parts: string[] = [];

    if (typeof content === 'string') {
        const text = normalizeTextForCompaction(content);
        if (text) {
            parts.push(text);
        }
    } else if (Array.isArray(content)) {
        for (const part of content) {
            // eslint-disable-next-line @typescript-eslint/no-explicit-any
            const partAny = part as any;
            if (part?.type === 'text') {
                const text = normalizeTextForCompaction(partAny.text || '');
                if (text) {
                    parts.push(text);
                }
            }
        }
    }

    return parts.join('\n').trim();
}

function extractLatestUserObjective(messages: ModelMessage[]): string | null {
    for (let i = messages.length - 1; i >= 0; i--) {
        const msg = messages[i];
        if (!msg || msg.role !== 'user') continue;
        const text = extractTextFromModelContent(msg.content);
        if (!text) continue;
        if (text.length > MAX_CONTINUATION_OBJECTIVE_LENGTH) {
            return `${text.slice(0, MAX_CONTINUATION_OBJECTIVE_LENGTH)}...`;
        }
        return text;
    }
    return null;
}

/**
 * Find the index at which to start keeping messages, based on conversational turn count.
 * A "turn" is a user message plus all subsequent non-user messages (assistant responses,
 * tool calls, tool results) until the next user message.
 * This ensures complete conversational exchanges are preserved rather than splitting
 * mid-turn on raw message counts.
 */
export function getKeepIndexByTurns(messages: Array<{ role: string }>, keepTurns: number): number {
    if (keepTurns <= 0 || messages.length === 0) return messages.length;

    let turnsFound = 0;

    for (let i = messages.length - 1; i >= 0; i--) {
        if (messages[i].role === 'user') {
            turnsFound++;
            if (turnsFound >= keepTurns) {
                return i;
            }
        }
    }

    // Fewer turns than requested — keep everything
    return 0;
}

function sanitizeModelMessagesForCompactionOutput(messages: ModelMessage[]): ModelMessage[] {
    return messages.map(message => {
        if (!Array.isArray(message.content)) {
            return message;
        }

        const sanitizedContent = message.content.map(part => {
            // eslint-disable-next-line @typescript-eslint/no-explicit-any
            const partAny = part as any;

            if (part?.type === 'tool-result') {
                const rawResult = partAny.result ?? partAny.output;
                if (rawResult !== undefined && rawResult !== null && typeof rawResult !== 'string') {
                    const serializedResult = JSON.stringify(rawResult);
                    if ('result' in partAny) {
                        return { ...partAny, result: serializedResult };
                    }
                    if ('output' in partAny) {
                        return { ...partAny, output: serializedResult };
                    }
                    return { ...partAny, result: serializedResult };
                }
            }

            return part;
        });

        return {
            ...message,
            content: sanitizedContent,
        };
    });
}

/**
 * Result of a compaction operation
 */
export interface CompactionResult {
    /** Generated summary of compacted messages */
    summary: string;
    /** Messages to keep (summary message + recent messages) */
    compactedMessages: UIMessage[];
    /** Original token count before compaction */
    originalTokenCount: number;
    /** Token count after compaction */
    compactedTokenCount: number;
    /** Number of messages that were compacted into summary */
    compactedMessageCount: number;
    /** IDs of messages that were compacted (for database deletion) */
    compactedMessageIds: string[];
    /** The summary message that was created */
    summaryMessage?: UIMessage;
    /** Whether compaction was successful */
    success: boolean;
    /** Error message if compaction failed */
    error?: string;
}

/**
 * Options for context compaction
 */
export interface CompactionOptions {
    /** Target token limit after compaction (should be less than context window) */
    targetTokenLimit: number;
    /** Number of recent conversational turns to always keep uncompacted (a turn = user message + all subsequent assistant/tool responses) */
    keepRecentMessages: number;
    /** AI model instance for generating summary */
    model: LanguageModel;
    /** Callback for progress updates */
    onProgress?: (stage: string, message: string) => void;
}

/**
 * Format messages for summary generation
 */
function formatMessagesForSummary(messages: UIMessage[]): string {
    const formatted: string[] = [];

    for (const msg of messages) {
        const role = msg.role.toUpperCase();
        const parts: string[] = [];

        for (const part of msg.parts || []) {
            // Use any casting for complex union types
            // eslint-disable-next-line @typescript-eslint/no-explicit-any
            const partAny = part as any;

            if (part.type === 'text') {
                const text = normalizeTextForCompaction(partAny.text || '');
                if (text) {
                    parts.push(text);
                }
            } else if (part.type === 'reasoning') {
                // Skip reasoning blocks in summary input
            } else if (part.type.startsWith('tool-')) {
                const toolName = partAny.toolName || partAny.name || 'unknown';
                const result = partAny.result || partAny.output || '';

                if (part.type.includes('result')) {
                    // Truncate long tool results
                    const resultStr = typeof result === 'string' ? result : JSON.stringify(result);
                    const normalizedResult = normalizeTextForCompaction(resultStr);
                    const truncatedResult = normalizedResult.length > 500 ? normalizedResult.slice(0, 500) + '...' : normalizedResult;
                    parts.push(`[Tool Result: ${truncatedResult}]`);
                } else {
                    parts.push(`[Tool Call: ${toolName}]`);
                }
            } else if (part.type === 'file') {
                parts.push(`[File attached]`);
            }
        }

        if (parts.length > 0) {
            formatted.push(`${role}:\n${parts.join('\n')}`);
        }
    }

    return formatted.join('\n\n---\n\n');
}

/**
 * Create a summary message from the generated summary text
 */
function createSummaryMessage(summary: string): UIMessage {
    return {
        id: `summary-${Date.now()}`,
        role: 'user',
        parts: [
            {
                type: 'text',
                text: `<context_summary>\n${summary}\n</context_summary>\n\n*[This is an auto-generated summary of earlier conversation. The detailed messages have been compacted to save context space.]*`,
            },
        ],
        metadata: { isCompactionSummary: true },
    };
}

function createSummaryAckMessage(): UIMessage {
    return {
        id: `summary-ack-${Date.now()}`,
        role: 'assistant',
        parts: [
            {
                type: 'text',
                text: 'Understood. I have reviewed the conversation summary and will continue from here.',
            },
        ],
        metadata: { isCompactionSummary: true },
    };
}

/**
 * Compact context by generating a summary of older messages
 */
export async function compactContext(messages: UIMessage[], systemPrompt: string, options: CompactionOptions): Promise<CompactionResult> {
    const { keepRecentMessages, model, onProgress } = options;
    // Note: targetTokenLimit is available in options but not currently used
    // It could be used in future to iteratively compact until under limit

    // Calculate original token count
    const originalTokenCount = estimateMessagesTokens(messages) + estimateTokensFromText(systemPrompt);

    // Split by conversational turns (user message + all subsequent responses = 1 turn)
    const keepStartIndex = getKeepIndexByTurns(messages, keepRecentMessages);

    // If nothing to compact, return as-is
    if (keepStartIndex === 0) {
        return {
            summary: '',
            compactedMessages: messages,
            originalTokenCount,
            compactedTokenCount: originalTokenCount,
            compactedMessageCount: 0,
            compactedMessageIds: [],
            success: true,
        };
    }

    onProgress?.('preparing', 'Preparing messages for summarization...');

    // Split messages: messages to compact vs messages to keep
    const messagesToKeep = messages.slice(keepStartIndex);
    const messagesToCompact = messages.slice(0, keepStartIndex);

    // Collect IDs of messages to be compacted
    const compactedMessageIds = messagesToCompact.map(m => m.id);

    onProgress?.('summarizing', `Summarizing ${messagesToCompact.length} messages...`);

    try {
        // Format messages for summary
        const formattedMessages = formatMessagesForSummary(messagesToCompact);

        // Generate summary using AI
        const result = await generateText({
            model,
            system: COMPACTION_SYSTEM_PROMPT,
            prompt: `Please summarize the following conversation:\n\n${formattedMessages}`,
        });

        const summary = result.text;

        if (!summary || summary.trim().length === 0) {
            throw new Error('Generated summary is empty');
        }

        // Create summary message with assistant ack to maintain user/assistant alternation
        const summaryMessage = createSummaryMessage(summary);
        const summaryAckMessage = createSummaryAckMessage();

        // Combine summary with kept messages
        const compactedMessages = [summaryMessage, summaryAckMessage, ...messagesToKeep];

        // Calculate new token count
        const compactedTokenCount = estimateMessagesTokens(compactedMessages) + estimateTokensFromText(systemPrompt);

        onProgress?.('completed', `Compacted ${messagesToCompact.length} messages into summary`);

        return {
            summary,
            compactedMessages,
            originalTokenCount,
            compactedTokenCount,
            compactedMessageCount: messagesToCompact.length,
            compactedMessageIds,
            summaryMessage,
            success: true,
        };
    } catch (error) {
        const errorMessage = error instanceof Error ? error.message : 'Unknown error during compaction';
        console.error('[ContextCompactor] Compaction failed:', errorMessage);

        onProgress?.('error', `Compaction failed: ${errorMessage}`);

        // Return original messages on failure
        return {
            summary: '',
            compactedMessages: messages,
            originalTokenCount,
            compactedTokenCount: originalTokenCount,
            compactedMessageCount: 0,
            compactedMessageIds: [],
            success: false,
            error: errorMessage,
        };
    }
}

/**
 * Fallback compaction: simple message truncation when AI summary fails
 * Keeps only the most recent messages
 */
export function fallbackCompaction(messages: UIMessage[], systemPrompt: string, keepRecentMessages: number): CompactionResult {
    const originalTokenCount = estimateMessagesTokens(messages) + estimateTokensFromText(systemPrompt);

    // Split by conversational turns
    const keepStartIndex = getKeepIndexByTurns(messages, keepRecentMessages);

    if (keepStartIndex === 0) {
        return {
            summary: '',
            compactedMessages: messages,
            originalTokenCount,
            compactedTokenCount: originalTokenCount,
            compactedMessageCount: 0,
            compactedMessageIds: [],
            success: true,
        };
    }

    const messagesToCompact = messages.slice(0, keepStartIndex);
    const keptMessages = messages.slice(keepStartIndex);
    const compactedMessageIds = messagesToCompact.map(m => m.id);

    // Create a simple notice message
    const noticeMessage: UIMessage = {
        id: `truncation-notice-${Date.now()}`,
        role: 'user',
        parts: [
            {
                type: 'text',
                text: `*[Earlier messages (${messagesToCompact.length} messages) have been removed to save context space. Recent conversation continues below.]*`,
            },
        ],
        metadata: { isCompactionSummary: true },
    };

    const noticeAckMessage = createSummaryAckMessage();
    const compactedMessages = [noticeMessage, noticeAckMessage, ...keptMessages];
    const compactedTokenCount = estimateMessagesTokens(compactedMessages) + estimateTokensFromText(systemPrompt);

    return {
        summary: '',
        compactedMessages,
        originalTokenCount,
        compactedTokenCount,
        compactedMessageCount: messagesToCompact.length,
        compactedMessageIds,
        summaryMessage: noticeMessage,
        success: true,
    };
}

/**
 * Result of a ModelMessage compaction operation
 */
export interface ModelMessageCompactionResult {
    /** Compacted messages including summary */
    messages: ModelMessage[];
    /** Number of messages that were compacted */
    compactedCount: number;
    /** Generated summary text */
    summary: string;
}

/**
 * Format ModelMessages for summary generation
 */
function formatModelMessagesForSummary(messages: ModelMessage[]): string {
    const formatted: string[] = [];

    for (const msg of messages) {
        const role = msg.role.toUpperCase();
        const parts: string[] = [];

        if (typeof msg.content === 'string') {
            const text = normalizeTextForCompaction(msg.content);
            if (text) {
                parts.push(text);
            }
        } else if (Array.isArray(msg.content)) {
            for (const part of msg.content) {
                // Use any casting for complex union types
                // eslint-disable-next-line @typescript-eslint/no-explicit-any
                const partAny = part as any;

                if (part.type === 'text') {
                    const text = normalizeTextForCompaction(partAny.text || '');
                    if (text) {
                        parts.push(text);
                    }
                } else if (part.type === 'tool-call') {
                    parts.push(`[Tool Call: ${partAny.toolName}]`);
                } else if (part.type === 'tool-result') {
                    const result = partAny.result || partAny.content || '';
                    const resultStr = typeof result === 'string' ? result : JSON.stringify(result);
                    const normalizedResult = normalizeTextForCompaction(resultStr);
                    const truncated = normalizedResult.length > 500 ? normalizedResult.slice(0, 500) + '...' : normalizedResult;
                    parts.push(`[Tool Result: ${truncated}]`);
                }
            }
        }

        if (parts.length > 0) {
            formatted.push(`${role}:\n${parts.join('\n')}`);
        }
    }

    return formatted.join('\n\n---\n\n');
}

/**
 * Create a summary message in ModelMessage format
 */
function createSummaryModelMessage(summary: string): ModelMessage {
    return {
        role: 'user',
        content: `<context_summary>\n${summary}\n</context_summary>\n\n*[This is an auto-generated summary of earlier conversation. Please continue based on this context.]*`,
    };
}

function createContinuationModelMessage(latestObjective: string | null): ModelMessage {
    const objectiveBlock = latestObjective ? `\n\nLatest user objective to keep working on:\n${latestObjective}` : '';

    return {
        role: 'user',
        content:
            `<system-reminder>\n` +
            `Context was compacted to stay within token limits. Continue the same in-progress task from where you left off. ` +
            `Do not restart from scratch and do not stop early.${objectiveBlock}\n` +
            `</system-reminder>`,
    };
}

/**
 * Compact ModelMessages directly for use in prepareStep hook
 * This function handles ModelMessage[] format without needing UIMessage conversion
 */
export async function compactModelMessages(
    messages: ModelMessage[],
    _systemPrompt: string,
    options: CompactionOptions
): Promise<ModelMessageCompactionResult | null> {
    const { keepRecentMessages, model, onProgress } = options;

    // Split by conversational turns (always keep at least 1 turn)
    const keepStartIndex = getKeepIndexByTurns(messages, Math.max(keepRecentMessages, 1));

    // If nothing to compact, return null
    if (keepStartIndex <= 0) {
        return null;
    }

    const messagesToKeep = messages.slice(keepStartIndex);
    const messagesToCompact = messages.slice(0, keepStartIndex);
    const latestObjective = extractLatestUserObjective(messages);

    onProgress?.('preparing', 'Preparing messages for summarization...');

    try {
        const formattedMessages = formatModelMessagesForSummary(messagesToCompact);

        const result = await generateText({
            model,
            system: COMPACTION_SYSTEM_PROMPT,
            prompt: `Please summarize the following conversation:\n\n${formattedMessages}`,
        });

        if (!result.text || result.text.trim().length === 0) {
            throw new Error('Generated summary is empty');
        }

        const summaryMessage = createSummaryModelMessage(result.text);
        const continuationMessage = createContinuationModelMessage(latestObjective);
        const compactedMessages = [summaryMessage, continuationMessage, ...sanitizeModelMessagesForCompactionOutput(messagesToKeep)];

        onProgress?.('completed', `Compacted ${messagesToCompact.length} messages`);

        return {
            messages: compactedMessages,
            compactedCount: messagesToCompact.length,
            summary: result.text,
        };
    } catch (error) {
        const errorMessage = error instanceof Error ? error.message : 'Unknown error during compaction';
        console.error('[ContextCompactor] ModelMessage compaction failed:', errorMessage);
        onProgress?.('error', `Compaction failed: ${errorMessage}`);
        return null;
    }
}
