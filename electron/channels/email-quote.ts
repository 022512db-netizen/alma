/**
 * Who wrote what in an email body.
 *
 * A reply carries the conversation so far below it: "On … X wrote:", "X 于…写道：",
 * "-----Original Message-----", or a block of "> " lines. Read as one text, the
 * user's own earlier words (their quote, their promise) look like the sender's.
 * The agent gets the new part and the history apart, and is told which address
 * is the user's.
 */

const ATTRIBUTION = [
    // Gmail/Apple Mail: "On Thu, Oct 29, 2026 at 10:41 PM yetone <a@b.c> wrote:" (may wrap once)
    /^[ \t]*On [^\n]{3,200}(?:\n[^\n]{0,120})?\bwrote:[ \t]*$/m,
    // Gmail zh: "yetone <a@b.c> 于2026年10月29日周四 22:41写道：" (may wrap inside the <address>)
    /^(?:[^\n]*<[^>\n]*\n)?[^\n]{0,200}于\s*\d{4}\s*年[^\n]{0,80}写道[:：]?[ \t]*$/m,
    // Outlook / Foxmail / QQ
    /^[ \t]*-{2,}\s*(?:Original Message|原始邮件|Forwarded message|转发的邮件)\s*-{2,}[ \t]*$/im,
    /^[ \t]*(?:From|发件人)[:：][^\n]*\n[ \t]*(?:Sent|Date|发送时间|日期)[:：]/im,
];

/** The first run of "> " lines (two or more) also starts the history. */
const QUOTE_BLOCK = /^>[^\n]*\n>/m;

export interface SplitBody {
    /** What the sender wrote in this message. */
    fresh: string;
    /** The quoted earlier messages ('' when there are none). */
    quoted: string;
}

export function splitQuotedReply(text: string): SplitBody {
    const body = (text ?? '').replace(/\r\n/g, '\n');
    let cut = -1;
    for (const re of [...ATTRIBUTION, QUOTE_BLOCK]) {
        const m = re.exec(body);
        if (m && m.index > 0 && (cut < 0 || m.index < cut)) cut = m.index;
    }
    if (cut < 0) return { fresh: body.trim(), quoted: '' };
    const fresh = body.slice(0, cut).trim();
    // Nothing above the history (a bare forward): keep it all as the message.
    if (!fresh) return { fresh: body.trim(), quoted: '' };
    return { fresh, quoted: body.slice(cut).trim() };
}

/** The bare address, lowercased: "Name <a@b.c>" → "a@b.c". */
export function bareAddress(addr: string | null | undefined): string {
    const s = (addr ?? '').trim();
    const m = s.match(/<([^>]+)>/);
    return (m ? m[1] : s).trim().toLowerCase();
}

/**
 * The text routed to the personal agent for one email: the new part first, then
 * the history, labelled, with the user's own address named.
 */
export function inboundEmailText(body: string, userAddress: string | null | undefined, limit = 20000): string {
    const { fresh, quoted } = splitQuotedReply(body);
    if (!quoted) return fresh.slice(0, limit);
    const me = (userAddress ?? '').trim();
    const head = `[Earlier messages quoted below — history, not part of this message.${me ? ` Anything written by ${me} there is the user's own words, not the sender's.` : ''}]`;
    return `${fresh}\n\n${head}\n${quoted}`.slice(0, limit);
}
