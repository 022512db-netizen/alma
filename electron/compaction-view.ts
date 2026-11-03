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

import { hasAssistantContentParts } from './assistant-content';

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
    // An indicator row sits where the thread ENDED when it was written, but its
    // summary stands in for rows that came before the kept tail. Emitting it at
    // the indicator's position put the summary AFTER the tail on the wire (the
    // model read "what happened earlier" last, and the next compaction never
    // recognised it as a leading summary to merge). Remember where the first
    // row this summary replaced would have been and splice it in there.
    let summarySlot: number | null = null;

    for (const row of rows) {
        if (row.metadata?.isCompacted) {
            summarySlot ??= messages.length;
            continue;
        }

        if (row.metadata?.isCompactionIndicator) {
            const summaryMessage = summaryMessageOf(row);
            if (summaryMessage) messages.splice(summarySlot ?? messages.length, 0, summaryMessage);
            summarySlot = null;
            continue;
        }

        const compactedPartsBefore = partialCompactionOffset(row);
        if (compactedPartsBefore === null) {
            pushRow(messages, row, row.message);
            continue;
        }
        const parts = row.message.parts || [];
        // The boundary swallowed every part: the row is effectively dead.
        summarySlot ??= messages.length;
        if (compactedPartsBefore >= parts.length) continue;
        // So is an assistant row whose live tail holds nothing but a step-start,
        // reasoning or blank text: sent as is it is an assistant message with
        // neither content nor tool calls, which strict providers reject.
        if (row.message.role === 'assistant' && !hasAssistantContentParts(parts.slice(compactedPartsBefore))) continue;
        pushRow(messages, row, {
            ...row.message,
            parts: parts.slice(compactedPartsBefore),
            metadata: { ...(row.message.metadata as Record<string, unknown> | undefined), compactedPartsBefore },
        });
    }

    return messages;
}

/**
 * The `user` message an indicator's summary re-materializes as, or null for a
 * summary-less indicator (fallback truncation), which must never leak its
 * human-facing divider text into the prompt.
 */
function summaryMessageOf(row: CompactionViewRow): UIMessage | null {
    const summary = row.metadata?.compactionSummary;
    if (typeof summary !== 'string' || summary.trim().length === 0) return null;
    return {
        id: row.message.id,
        role: 'user',
        parts: [{ type: 'text', text: wrapCompactionSummary(summary) }],
        // Marks this as compaction plumbing so the keep-boundary logic
        // never counts it as a real conversational turn.
        metadata: { isCompactionSummary: true },
    };
}

/** Positive part offset of a partially compacted row, or null when the row is whole. */
function partialCompactionOffset(row: CompactionViewRow): number | null {
    const raw = row.metadata?.compactedPartsBefore;
    if (typeof raw !== 'number' || !Number.isFinite(raw) || raw <= 0) return null;
    if (row.metadata?.isCompactionIndicator) return null;
    return Math.floor(raw);
}

/**
 * Render a sent-at instant as LOCAL wall-clock time with an explicit offset.
 * A bare UTC ISO string made models compare "2026-09-12T23:30Z" against the
 * local "today 2026-09-13" and call a message from this morning "yesterday"
 * for every user east of UTC. Uses the sender's recorded zone, else the host
 * zone (Alma runs on the user's machine), and says which one it is.
 */
export function formatSentAtLocal(iso: string, sourceZone: string | null, hostZone?: string): string {
    const date = new Date(iso);
    const tryFormat = (timeZone: string | undefined): string | null => {
        try {
            const parts = Object.fromEntries(
                new Intl.DateTimeFormat('en-US', {
                    timeZone,
                    year: 'numeric',
                    month: '2-digit',
                    day: '2-digit',
                    hour: '2-digit',
                    minute: '2-digit',
                    second: '2-digit',
                    weekday: 'short',
                    hourCycle: 'h23',
                    timeZoneName: 'longOffset',
                })
                    .formatToParts(date)
                    .map(p => [p.type, p.value])
            );
            const offset = parts.timeZoneName === 'GMT' ? 'UTC+00:00' : String(parts.timeZoneName).replace('GMT', 'UTC');
            const zone = timeZone || Intl.DateTimeFormat().resolvedOptions().timeZone;
            return `${parts.year}-${parts.month}-${parts.day} ${parts.hour}:${parts.minute}:${parts.second} ${parts.weekday} (${zone}, ${offset})`;
        } catch {
            return null;
        }
    };
    if (sourceZone) {
        const local = tryFormat(sourceZone);
        if (local) return `${local} sender local time`;
    }
    const local = tryFormat(hostZone);
    return local ? `${local} host local time; sender timezone not recorded` : `${iso}; original local timezone unknown`;
}

function pushRow(messages: UIMessage[], row: CompactionViewRow, message: UIMessage): void {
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
                              text: `[Message sent-at: ${formatSentAtLocal(iso, timeZone)} (= ${iso}); message time is not event/due/completion time.]`,
                          },
                          ...(message.parts || []),
                      ]
                    : message.parts,
        });
    } else {
        messages.push(message);
    }
}
