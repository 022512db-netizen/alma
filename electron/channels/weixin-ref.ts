/**
 * WeChat quote-reply (ref_msg) resolution.
 *
 * A quote reply carries `ref_msg` on its text item. Sometimes the quoted
 * message rides along in `ref_msg.message_item`; sometimes only its server id
 * does (`svrid` and friends), and the old code then dropped the quote without a
 * word, so the model answered the bare reply text. We remember the text of
 * recent messages in both directions by every id we see, look the quote up by
 * id, and when it still can't be restored, say so to the model instead of
 * silently ignoring it.
 */

import * as fs from 'fs';
import * as path from 'path';

/** Field names an id of a message (or of the message a ref points at) may use. */
const ID_FIELDS = ['svrid', 'svr_id', 'server_id', 'msg_id', 'msgid', 'message_id', 'new_msg_id', 'client_id'] as const;

export interface RefLike {
    message_item?: { text_item?: { text?: string } } & Record<string, unknown>;
    title?: string;
    [key: string]: unknown;
}

/** Every id a message-like object carries, as strings ("0" and empty ignored). */
export function idsOf(obj: Record<string, unknown> | null | undefined): string[] {
    if (!obj || typeof obj !== 'object') return [];
    const out: string[] = [];
    for (const f of ID_FIELDS) {
        const v = obj[f];
        if ((typeof v === 'string' && v.trim() && v !== '0') || (typeof v === 'number' && v !== 0) || typeof v === 'bigint') {
            out.push(String(v).trim());
        }
    }
    return out;
}

/** Id fields whose uint64 values JSON.parse would round. */
const LOSSLESS_FIELDS = ID_FIELDS.filter(f => f !== 'client_id').join('|');
const LOSSLESS_RE = new RegExp(`"(${LOSSLESS_FIELDS})"(\\s*:\\s*)(-?\\d+)(?=\\s*[,}\\]])`, 'g');

/**
 * JSON.parse for iLink responses that keeps message ids exact. Ids are uint64;
 * as bare JSON numbers JSON.parse rounds them past 2^53, so a message
 * remembered under its rounded `message_id` never matched the quote's exact
 * `svr_id` string and every quote of a remembered message came through empty
 * (Discord: zixiangcode). Inside a JSON string a key's quotes are escaped, so
 * the pattern can only match a real property.
 */
export function parseWeixinJson(text: string): ReturnType<typeof JSON.parse> {
    return JSON.parse(text.replace(LOSSLESS_RE, (_m, key: string, sep: string, num: string) => `"${key}"${sep}"${num}"`));
}

/**
 * Bounded id → text memory of recent messages (inbound and outbound). With a
 * file it survives restarts: a quote of a message from before Alma restarted
 * (an update, say) is restored too.
 */
export class RecentTextStore {
    private map = new Map<string, string>();
    private saveTimer: ReturnType<typeof setTimeout> | null = null;

    constructor(
        private readonly limit = 2000,
        private readonly file?: string
    ) {
        if (!file) return;
        try {
            const entries = JSON.parse(fs.readFileSync(file, 'utf-8')) as unknown;
            if (Array.isArray(entries)) {
                for (const e of entries) {
                    if (Array.isArray(e) && typeof e[0] === 'string' && typeof e[1] === 'string') this.map.set(e[0], e[1]);
                }
            }
            this.trim();
        } catch {
            /* none yet */
        }
    }

    remember(ids: string[], text: string): void {
        const t = text.trim();
        if (!t || !ids.length) return;
        for (const id of ids) {
            this.map.delete(id);
            this.map.set(id, t);
        }
        this.trim();
        this.scheduleSave();
    }

    /** Write pending changes now (tests, shutdown). */
    flush(): void {
        if (this.saveTimer) clearTimeout(this.saveTimer);
        this.saveTimer = null;
        if (!this.file) return;
        try {
            fs.mkdirSync(path.dirname(this.file), { recursive: true });
            const tmp = `${this.file}.tmp`;
            fs.writeFileSync(tmp, JSON.stringify([...this.map]), { encoding: 'utf-8', mode: 0o600 });
            fs.renameSync(tmp, this.file);
        } catch {
            /* best effort */
        }
    }

    private scheduleSave(): void {
        if (!this.file || this.saveTimer) return;
        this.saveTimer = setTimeout(() => this.flush(), 2_000);
        this.saveTimer.unref?.();
    }

    private trim(): void {
        while (this.map.size > this.limit) {
            const oldest = this.map.keys().next().value;
            if (oldest === undefined) break;
            this.map.delete(oldest);
        }
    }

    lookup(ids: string[]): string | undefined {
        for (const id of ids) {
            const t = this.map.get(id);
            if (t) return t;
        }
        return undefined;
    }
}

const QUOTE_MAX = 1000;

/**
 * The context line to prepend for a quote, or null when the item quotes
 * nothing. Never returns null for a ref that exists: an unrestorable quote is
 * reported as such.
 */
export function quoteContext(ref: RefLike | null | undefined, store: RecentTextStore): string | null {
    if (!ref || typeof ref !== 'object') return null;
    const parts: string[] = [];
    const title = typeof ref.title === 'string' ? ref.title.trim() : '';
    const inline = ref.message_item?.text_item?.text?.trim() ?? '';
    const ids = [...idsOf(ref), ...idsOf(ref.message_item)];
    const body = inline || store.lookup(ids) || '';
    if (title) parts.push(title);
    if (body && body !== title) parts.push(body.length > QUOTE_MAX ? `${body.slice(0, QUOTE_MAX)}…` : body);
    if (parts.length > 0) return `[引用: ${parts.join(' | ')}]`;
    return ids.length > 0
        ? `[引用了一条消息（编号 ${ids[0]}），但无法还原其内容 / quoted a message whose content could not be restored]`
        : '[引用了一条消息，但无法还原其内容 / quoted a message whose content could not be restored]';
}
