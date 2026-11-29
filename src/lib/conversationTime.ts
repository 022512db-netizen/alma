import { isRecoveryText } from './recoveryMessage';

export interface ConversationChronology {
    firstUserMessageAt: string | null;
    lastUserMessageAt: string | null;
    coverage: 'active-path';
}

export function validMessageTimeZone(value: unknown): string | undefined {
    if (typeof value !== 'string' || value.length > 100) return undefined;
    try {
        return new Intl.DateTimeFormat('en', { timeZone: value }).resolvedOptions().timeZone;
    } catch {
        return undefined;
    }
}

/** Remote callers may be in a different zone from the host. Never invent it. */
export function messageOriginMetadata(metadata?: Record<string, unknown>, source = 'app'): Record<string, unknown> {
    const zone = validMessageTimeZone(metadata?.sentAtTimeZone);
    return { ...metadata, source, sentAtTimeZone: zone || 'unknown' };
}

interface TimeRow {
    createdAt?: string;
    timestamp?: string;
    metadata?: { source?: unknown; automated?: unknown; isCompactionIndicator?: unknown } | null;
    message: { role: string; parts?: Array<{ type: string; text?: unknown }> };
    parentToolCallId?: string | null;
}

export function messageSendTime(row: { createdAt?: string; timestamp?: string }): Date | null {
    for (const value of [row.createdAt, row.timestamp]) {
        if (value && Number.isFinite(Date.parse(value))) return new Date(value);
    }
    return null;
}

export function isUserParticipation(row: TimeRow): boolean {
    if (row.message.role !== 'user' || row.parentToolCallId || row.metadata?.isCompactionIndicator) return false;
    if (row.metadata?.automated || ['cron', 'heartbeat', 'system', 'loop', 'goal', 'background-resume', 'auto', 'recovery'].includes(String(row.metadata?.source)))
        return false;
    // Older jobs predate source metadata; their injected envelope is explicit.
    const first = row.message.parts?.find(part => part.type === 'text')?.text;
    return typeof first !== 'string' || !(first.startsWith('[System Event - CronJob "') || isRecoveryText(first));
}

export function conversationChronology(rows: TimeRow[]): ConversationChronology {
    let first: number | null = null;
    let last: number | null = null;
    for (const row of rows) {
        if (!isUserParticipation(row)) continue;
        const time = messageSendTime(row)?.getTime();
        if (time === undefined) continue;
        first = first === null ? time : Math.min(first, time);
        last = last === null ? time : Math.max(last, time);
    }
    return {
        firstUserMessageAt: first === null ? null : new Date(first).toISOString(),
        lastUserMessageAt: last === null ? null : new Date(last).toISOString(),
        coverage: 'active-path',
    };
}

export function localDateKey(date: Date): string {
    return `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, '0')}-${String(date.getDate()).padStart(2, '0')}`;
}

export function projectConversationChronology(
    threads: Array<{ metadata?: { chronology?: { firstUserMessageAt: string | null; lastUserMessageAt: string | null; coverage: string } } }>
) {
    const known = threads.flatMap(thread => (thread.metadata?.chronology ? [thread.metadata.chronology] : []));
    const complete = known.length === threads.length && known.every(time => time.coverage === 'active-path');
    const first = known.flatMap(time => (time.firstUserMessageAt ? [time.firstUserMessageAt] : [])).sort()[0] || null;
    const last =
        known
            .flatMap(time => (time.lastUserMessageAt ? [time.lastUserMessageAt] : []))
            .sort()
            .reverse()[0] || null;
    return { firstUserMessageAt: complete ? first : null, lastUserMessageAt: last, complete };
}
