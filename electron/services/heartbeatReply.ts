import { isNoOutputSentinel } from '../../shared/lib/noOutputReply';

export { isNoOutputNotice, isNoOutputSentinel } from '../../shared/lib/noOutputReply';

/**
 * The one rule for "this heartbeat reply means nothing needs attention".
 *
 * The heartbeat service uses it to skip Telegram delivery; the server uses it
 * to keep the same turn from raising a desktop toast, a phone push or an
 * unread dot — an all-clear that pings the user is the opposite of all-clear.
 */
export function isHeartbeatOkText(text: string): boolean {
    const t = text.trim().replace(/\s+/g, ' ');
    return /^HEARTBEAT_OK/i.test(t) || /HEARTBEAT_OK\s*$/i.test(t);
}

/** Joined text parts of a stored assistant message. */
export function replyTextOf(message: { parts?: unknown } | undefined | null): string {
    const parts = Array.isArray(message?.parts) ? message.parts : [];
    return parts
        .filter(
            (p): p is { type: 'text'; text: string } =>
                (p as { type?: string })?.type === 'text' &&
                typeof (p as { text?: unknown }).text === 'string' &&
                !(p as { parentToolCallId?: unknown }).parentToolCallId
        )
        .map(p => p.text)
        .join('\n')
        .trim();
}

/** A heartbeat turn whose reply is the all-clear: finish it without telling anyone. */
export function isQuietHeartbeatCompletion(source: string | undefined, message: { parts?: unknown } | undefined | null): boolean {
    return source === 'heartbeat' && isHeartbeatOkText(replyTextOf(message));
}

/**
 * The reply of a background run that has nothing to say: no text at all
 * (null, empty, whitespace — a run that only called tools), the no-output
 * sentinel, or a heartbeat all-clear. Such a run posts nothing anywhere.
 */
export function isQuietRunReply(text: string | null | undefined): boolean {
    const t = (text ?? '').trim();
    return !t || isNoOutputSentinel(t) || isHeartbeatOkText(t);
}
