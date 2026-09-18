/**
 * The team invite link — one string the organizer hands out:
 *
 *     <hostUrl>#<code>[,<host>:<port>…]
 *
 * The code rides in the fragment so it never reaches a server if someone
 * opens the link in a browser. Up to three more `host:port` pairs may follow
 * the code: the host's other addresses (its LAN interfaces behind a relay
 * URL, or the remaining interfaces behind a LAN one), tried in turn when the
 * first is out of reach from the member's machine.
 *
 * Shared by the main process (which builds and redeems links) and the
 * renderer (which gates the Join button), so both agree on what a link is.
 */

export interface ParsedInviteLink {
    hostUrl: string;
    code: string;
    /** Fallback addresses as `http://host:port`, in the order to try them. */
    lan: string[];
}

/** At most this many extra addresses go into a link — VPN and container interfaces would make it unreadable. */
export const INVITE_HINTS_IN_LINK = 3;

/** Full-width punctuation an IME may have swapped in while the link passed through a chat. */
const FULL_WIDTH: Record<string, string> = { '，': ',', '：': ':', '＃': '#', '．': '.', '／': '/' };

const LINK = /(https?:\/\/[^\s#,，]+)#([A-Za-z0-9_-]+)((?:\s*,\s*[A-Za-z0-9.-]+:\d{1,5})*)/;

/**
 * Finds the invite link in whatever was pasted — the bare link, or a chat
 * message that also carries greetings, a trailing full stop, line wraps at
 * the commas, or full-width punctuation. Null when there is no link in it.
 */
export function parseInviteLink(raw: string): ParsedInviteLink | null {
    const text = raw.replace(/[，：＃．／]/g, ch => FULL_WIDTH[ch]);
    const m = LINK.exec(text);
    if (!m) return null;
    const lan = m[3]
        .split(',')
        .map(s => s.trim())
        .filter(Boolean)
        .map(hp => `http://${hp}`);
    return { hostUrl: m[1], code: m[2], lan };
}

/** `hostUrls[0]#code,<the rest as host:port>` — the first address is the one the member tries first. */
export function buildInviteLink(hostUrls: readonly string[], code: string): string | null {
    const [primary, ...rest] = hostUrls;
    if (!primary) return null;
    const hints = rest
        .map(u => u.replace(/^https?:\/\//, '').replace(/\/+$/, ''))
        .slice(0, INVITE_HINTS_IN_LINK)
        .join(',');
    return `${primary}#${code}${hints ? `,${hints}` : ''}`;
}
