/**
 * THE single rulebook for turning stored thread rows into the message list the
 * LLM actually sees, with respect to compaction state.
 *
 * Four call sites used to carry hand-rolled copies of this filter (main
 * generation, manual /compact, GET context-usage, post-response usage
 * broadcast) — exactly the divergence PM-143 lesson 3 warned about. They had
 * already drifted: the main-generation copy let a compaction indicator WITHOUT
 * a summary (fallbackCompaction produces those) fall through as a regular
 * message, so the literal "🗜️ **Context Compacted**" divider text was sent to
 * the model as assistant output.
 *
 * Rules:
 * - A row marked `isCompacted` is dead: its content lives on in a summary.
 * - A compaction indicator WITH a summary re-materializes as a `user` message
 *   wrapping the summary. It keeps the indicator's own id so a LATER
 *   compaction can mark the indicator itself as compacted in turn.
 * - A compaction indicator WITHOUT a summary (pure truncation) contributes
 *   nothing — it must never leak its human-facing divider text into the
 *   prompt.
 */

import type { UIMessage } from 'ai';

export interface CompactionViewRow {
    id: string;
    message: UIMessage;
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    metadata?: Record<string, any> | null;
}

export const COMPACTION_SUMMARY_TAG = 'context_from_earlier_conversation';

export function wrapCompactionSummary(summary: string): string {
    return `<${COMPACTION_SUMMARY_TAG}>\n${summary}\n</${COMPACTION_SUMMARY_TAG}>`;
}

/**
 * Map stored rows to the effective LLM-facing message list.
 */
export function buildEffectiveMessages(rows: CompactionViewRow[]): UIMessage[] {
    const messages: UIMessage[] = [];

    for (const row of rows) {
        if (row.metadata?.isCompacted) continue;

        if (row.metadata?.isCompactionIndicator) {
            const summary = row.metadata?.compactionSummary;
            if (typeof summary === 'string' && summary.trim().length > 0) {
                messages.push({
                    id: row.message.id,
                    role: 'user',
                    parts: [{ type: 'text', text: wrapCompactionSummary(summary) }],
                    // Marks this as compaction plumbing so the keep-boundary logic
                    // never counts it as a real conversational turn.
                    metadata: { isCompactionSummary: true },
                });
            }
            // Summary-less indicators (fallback truncation) contribute nothing.
            continue;
        }

        messages.push(row.message);
    }

    return messages;
}
