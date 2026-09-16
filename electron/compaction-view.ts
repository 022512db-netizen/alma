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
 * - A row marked `compactedPartsBefore: n` is PARTIALLY dead: its first `n`
 *   parts (completed tool steps of one huge agentic turn) live on in a
 *   summary, the rest is still live. The effective message carries the offset
 *   in its metadata so a later compaction can extend the boundary.
 */

import type { UIMessage } from 'ai';

export interface CompactionViewRow {
    id: string;
    message: UIMessage;
    createdAt?: string;
    timestamp?: string;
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

        const compactedPartsBefore = partialCompactionOffset(row);
        if (compactedPartsBefore === null) {
            pushRow(messages, row, row.message);
            continue;
        }
        const parts = row.message.parts || [];
        // The boundary swallowed every part: the row is effectively dead.
        if (compactedPartsBefore >= parts.length) continue;
        pushRow(messages, row, {
            ...row.message,
            parts: parts.slice(compactedPartsBefore),
            metadata: { ...(row.message.metadata as Record<string, unknown> | undefined), compactedPartsBefore },
        });
    }

    return messages;
}

/** Positive part offset of a partially compacted row, or null when the row is whole. */
function partialCompactionOffset(row: CompactionViewRow): number | null {
    const raw = row.metadata?.compactedPartsBefore;
    if (typeof raw !== 'number' || !Number.isFinite(raw) || raw <= 0) return null;
    if (row.metadata?.isCompactionIndicator) return null;
    return Math.floor(raw);
}

function pushRow(messages: UIMessage[], row: CompactionViewRow, message: UIMessage): void {
    if (row.metadata?.isCompactionIndicator) {
        const summary = row.metadata?.compactionSummary;
        if (typeof summary === 'string' && summary.trim().length > 0) {
            messages.push({
                id: message.id,
                role: 'user',
                parts: [{ type: 'text', text: wrapCompactionSummary(summary) }],
                // Marks this as compaction plumbing so the keep-boundary logic
                // never counts it as a real conversational turn.
                metadata: { isCompactionSummary: true },
            });
        }
        // Summary-less indicators (fallback truncation) contribute nothing.
        return;
    }

    const sentAt = row.createdAt || row.timestamp;
    if (sentAt && Number.isFinite(Date.parse(sentAt))) {
        const iso = new Date(sentAt).toISOString();
        const timeZone = typeof row.metadata?.sentAtTimeZone === 'string' ? row.metadata.sentAtTimeZone : null;
        // Preserve DB time through model conversion and compaction, without
        // changing the original stored text or mistaking it for event time.
        messages.push({
            ...message,
            metadata: { ...(message.metadata as Record<string, unknown> | undefined), sentAt: iso, ...(timeZone ? { sentAtTimeZone: timeZone } : {}) },
            parts:
                message.role === 'user'
                    ? [
                          {
                              type: 'text',
                              text: `[Message sent-at: ${iso}${timeZone ? `; original timezone: ${timeZone}` : '; original local timezone unknown'}; message time is not event/due/completion time.]`,
                          },
                          ...(message.parts || []),
                      ]
                    : message.parts,
        });
    } else {
        messages.push(message);
    }
}
