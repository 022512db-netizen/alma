// Inline hidden channel the model uses to hand us a one-line task overview for
// the desktop notification. The model is instructed (see <notification_protocol>
// in the system prompt) to end every reply with a single
// `<alma_notification>…</alma_notification>` block; we strip it from everything
// the user sees / we persist and surface its content as the notification body.
export const ALMA_NOTIFICATION_OPEN = '<alma_notification>';
export const ALMA_NOTIFICATION_CLOSE = '</alma_notification>';

/**
 * Drop the longest suffix of `s` that is a *proper prefix* of the opening tag,
 * so a partially-arrived "<alma_no" never flashes on screen during streaming.
 * A literal "<" that never grows into the tag is revealed on the next tick once
 * it diverges from the opening tag.
 */
function withholdPartialAlmaTagSuffix(s: string): string {
    const maxLen = Math.min(s.length, ALMA_NOTIFICATION_OPEN.length - 1);
    for (let n = maxLen; n > 0; n--) {
        if (ALMA_NOTIFICATION_OPEN.startsWith(s.slice(s.length - n))) {
            return s.slice(0, s.length - n);
        }
    }
    return s;
}

/**
 * Streaming-safe stripper for the `<alma_notification>…</alma_notification>`
 * channel. Runs on the FULL cumulative text each streaming tick (UI parts carry
 * the whole text-so-far), so it is built to be:
 *  - monotonic: the visible output never shrinks between ticks (no flicker, and
 *    the length-diff delta tracker never sees a negative slice), and
 *  - partial-safe: a half-arrived opening tag is withheld until it either
 *    completes (then hidden) or diverges (then revealed); a half-arrived body /
 *    closing tag stays hidden because we hide everything past an unclosed open.
 * Returns the cleaned text plus the last fully-closed notification body found.
 */
export function stripAlmaNotification(text: string): { text: string; notification?: string } {
    const firstOpen = text.indexOf(ALMA_NOTIFICATION_OPEN);
    if (firstOpen === -1) {
        // No complete opening tag anywhere. Only cost is withholding a possible
        // partial tag forming at the very tail — cheap, touches the last chars.
        const withheld = withholdPartialAlmaTagSuffix(text);
        return withheld === text ? { text } : { text: withheld };
    }

    let out = '';
    let notification: string | undefined;
    let i = 0;
    for (;;) {
        const openIdx = text.indexOf(ALMA_NOTIFICATION_OPEN, i);
        if (openIdx === -1) {
            out += withholdPartialAlmaTagSuffix(text.slice(i));
            break;
        }
        out += text.slice(i, openIdx);
        const contentStart = openIdx + ALMA_NOTIFICATION_OPEN.length;
        const closeIdx = text.indexOf(ALMA_NOTIFICATION_CLOSE, contentStart);
        if (closeIdx === -1) {
            // Opening tag arrived but body/close still streaming — hide the rest.
            break;
        }
        const body = text.slice(contentStart, closeIdx).trim();
        if (body) notification = body;
        i = closeIdx + ALMA_NOTIFICATION_CLOSE.length;
    }
    return { text: out, notification };
}

/**
 * Apply {@link stripAlmaNotification} across a message's text parts (and the
 * AttemptCompletion result). Other tool /
 * reasoning / other parts pass through by reference (so in-place mutations like
 * tool-duration annotation downstream still land); only changed text parts get
 * fresh objects. Returns the original `parts` reference when nothing changed so
 * callers can cheaply detect the common no-tag case.
 */
export function stripAlmaNotificationFromParts<T extends { type?: string; text?: unknown }>(
    parts: T[] | undefined
): { parts: T[] | undefined; notification?: string } {
    if (!Array.isArray(parts) || parts.length === 0) return { parts };
    let notification: string | undefined;
    let changed = false;
    const out = parts.map(part => {
        if (part?.type === 'text' && typeof part.text === 'string') {
            const res = stripAlmaNotification(part.text);
            if (res.notification) notification = res.notification;
            if (res.text !== part.text) {
                changed = true;
                return { ...part, text: res.text } as T;
            }
        } else if (part?.type === 'tool-AttemptCompletion') {
            // A turn that ends with AttemptCompletion often puts the tag inside
            // `result`, which every channel bridge sends as the reply. Cleaned in
            // place so the stored part stays the same object (see above).
            for (const key of ['input', 'output'] as const) {
                const holder = (part as Record<string, unknown>)[key] as { result?: unknown } | undefined;
                if (holder && typeof holder.result === 'string') {
                    const res = stripAlmaNotification(holder.result);
                    if (res.notification) notification = res.notification;
                    if (res.text !== holder.result) holder.result = res.text.trimEnd();
                }
            }
        }
        return part;
    });
    return { parts: changed ? out : parts, notification };
}
