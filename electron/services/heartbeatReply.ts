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
        .filter((p): p is { type: 'text'; text: string } => (p as { type?: string })?.type === 'text' && typeof (p as { text?: unknown }).text === 'string')
        .map(p => p.text)
        .join('\n')
        .trim();
}

/** A heartbeat turn whose reply is the all-clear: finish it without telling anyone. */
export function isQuietHeartbeatCompletion(source: string | undefined, message: { parts?: unknown } | undefined | null): boolean {
    return source === 'heartbeat' && isHeartbeatOkText(replyTextOf(message));
}
