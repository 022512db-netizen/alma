/** Discord rejects message content longer than this (UTF-16 code units). */
export const DISCORD_MESSAGE_LIMIT = 2000;

const FENCE_LINE = /^\s*(`{3,}|~{3,})(.*)$/;
// Room for "\n" + a closing fence appended to a chunk cut inside a code block.
const CLOSE_RESERVE = 12;
const MAX_REOPEN_LINE = 100;

/**
 * Split text into Discord-sized messages instead of truncating it.
 *
 * Cuts prefer a newline, then a space, in the back half of the window, and
 * never split a surrogate pair. A cut inside a ``` code block closes the fence
 * and reopens it (with its language) at the top of the next message, so each
 * part still renders as code.
 */
export function splitDiscordMessage(text: string, limit = DISCORD_MESSAGE_LIMIT): string[] {
    if (!Number.isInteger(limit) || limit < 64) throw new Error('Invalid Discord message limit');
    if (text.length <= limit) return [text];

    const chunks: string[] = [];
    let rest = text;
    let reopen = '';
    while (rest) {
        const prefix = reopen ? `${reopen}\n` : '';
        const body = prefix + rest;
        if (body.length <= limit) {
            chunks.push(body);
            break;
        }

        const window = limit - CLOSE_RESERVE;
        const floor = prefix.length + Math.floor((window - prefix.length) / 2);
        let cut = body.lastIndexOf('\n', window);
        let skip = 1;
        if (cut <= floor) {
            cut = body.lastIndexOf(' ', window);
            if (cut <= floor) {
                cut = window;
                skip = 0;
                const last = body.charCodeAt(cut - 1);
                if (last >= 0xd800 && last <= 0xdbff) cut--;
            }
        }

        let piece = body.slice(0, cut);
        rest = body.slice(cut + skip);
        const open = openFenceAtEnd(piece);
        if (open) {
            piece += `\n${open.marker}`;
            reopen = open.line.length <= MAX_REOPEN_LINE ? open.line : open.marker;
        } else {
            reopen = '';
        }
        chunks.push(piece);
    }
    return chunks;
}

/** The fence still open at the end of `text`, if any (CommonMark-style matching). */
function openFenceAtEnd(text: string): { marker: string; line: string } | null {
    let open: { marker: string; line: string } | null = null;
    for (const line of text.split('\n')) {
        const match = FENCE_LINE.exec(line);
        if (!match) continue;
        const marker = match[1];
        if (!open) {
            open = { marker, line: line.trim() };
        } else if (marker[0] === open.marker[0] && marker.length >= open.marker.length && !match[2].trim()) {
            open = null;
        }
    }
    return open;
}
