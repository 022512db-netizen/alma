import { validMessageTimeZone } from '../shared/lib/conversationTime';

export interface MemoryOriginAnchor {
    messageId: string;
    sentAt: string;
    timeZone: string;
}

export const MEMORY_TIME_RULES = `Preserve original message sent-at timestamps and known timezones. Resolve relative dates against the ORIGINAL message, never memory creation/access/update time or today's date. Store absolute event, planned deadline and actual completion dates separately in the memory content. For time-sensitive memories, also include the original source sent-at and timezone in the content so the anchor survives independent retrieval. A promise is not completion; importing an old record does not make its event recent. Preserve these distinctions through deduplication and synthesis. Unknown source dates/timezones must remain unknown; do not infer them from memory saved-at.`;

export function validatedMemoryAnchors(value: unknown): MemoryOriginAnchor[] {
    if (!Array.isArray(value)) return [];
    const unique = new Map<string, MemoryOriginAnchor>();
    for (const entry of value) {
        if (!entry || typeof entry !== 'object') continue;
        const row = entry as Record<string, unknown>;
        if (typeof row.messageId !== 'string' || typeof row.sentAt !== 'string' || !Number.isFinite(Date.parse(row.sentAt))) continue;
        const anchor = { messageId: row.messageId, sentAt: new Date(row.sentAt).toISOString(), timeZone: validMessageTimeZone(row.timeZone) || 'unknown' };
        unique.set(JSON.stringify(anchor), anchor);
    }
    return [...unique.values()];
}

export function memoryAnchorsFromMessages(messages: Array<{ id: string; role: string; metadata?: unknown }>): MemoryOriginAnchor[] {
    return validatedMemoryAnchors(
        messages.flatMap(message => {
            if (message.role !== 'user' || !message.metadata || typeof message.metadata !== 'object') return [];
            const metadata = message.metadata as Record<string, unknown>;
            if (metadata.isCompactionSummary) return [];
            return [{ messageId: message.id, sentAt: metadata.sentAt, timeZone: metadata.sentAtTimeZone }];
        })
    );
}

export function memoryTemporalContext(memory: { createdAt: string; metadata: unknown }): string {
    const metadata = memory.metadata && typeof memory.metadata === 'object' ? (memory.metadata as Record<string, unknown>) : {};
    const anchors = validatedMemoryAnchors(metadata.originAnchors);
    const savedAt = Number.isFinite(Date.parse(memory.createdAt)) ? new Date(memory.createdAt).toISOString() : 'unknown';
    return `[Memory saved-at: ${savedAt}; ${anchors.length ? `source-message anchors: ${JSON.stringify(anchors)}` : 'original message time/timezone unknown'}; saved-at is NOT event/due/completion time.]`;
}

/** Equal wording with different original dates may describe different events. */
export function temporalDuplicateIdentity(memory: { id: string; metadata: unknown }): string {
    const metadata = memory.metadata && typeof memory.metadata === 'object' ? (memory.metadata as Record<string, unknown>) : {};
    const anchors = validatedMemoryAnchors(metadata.originAnchors);
    if (anchors.length) return JSON.stringify(anchors.map(anchor => JSON.stringify(anchor)).sort());
    return metadata.durability === 'temporary' ? `unknown-source:${memory.id}` : '';
}

export function requiresTemporalMediation(memories: Array<{ metadata: unknown }>): boolean {
    return memories.some(memory => {
        const metadata = memory.metadata && typeof memory.metadata === 'object' ? (memory.metadata as Record<string, unknown>) : {};
        return metadata.durability === 'temporary' || validatedMemoryAnchors(metadata.originAnchors).length > 0;
    });
}
