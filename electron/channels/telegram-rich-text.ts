/**
 * Rich messages (Bot API 10.1): a formatted message arrives as
 * message.rich_message {blocks: [RichBlock…]} with no text and no caption,
 * so everything that reads text || caption saw nothing and the group
 * history, the group log and state.json said "[media]" (X: @Orz_C).
 * withRichText gives such a message (and the message it replies to) a plain
 * text before anything reads it. Go's twin: server-go/internal/telegrambridge/richtext.go.
 */

type Json = Record<string, unknown>;

const obj = (v: unknown): Json | null => (v && typeof v === 'object' && !Array.isArray(v) ? (v as Json) : null);
const str = (v: unknown): string => (typeof v === 'string' ? v : '');
const arr = (v: unknown): unknown[] => (Array.isArray(v) ? v : []);

/** A RichText as plain text: a string, an array of RichText, or an object whose words are its text. */
export function richText(v: unknown): string {
    if (typeof v === 'string') return v;
    if (Array.isArray(v)) return v.map(richText).join('');
    const o = obj(v);
    if (!o) return '';
    switch (o.type) {
        case 'custom_emoji':
            return str(o.alternative_text);
        case 'mathematical_expression':
            return str(o.expression);
        case 'button':
            return richText(obj(o.button)?.text);
    }
    return richText(o.text);
}

/** A RichBlockCaption (or, for a table, a RichText). */
function richCaption(c: unknown): string {
    const o = obj(c);
    if (o && o.type === undefined) {
        const cr = richText(o.credit);
        return cr ? `${richText(o.text)} — ${cr}`.trim() : richText(o.text);
    }
    return richText(c);
}

const withCaption = (head: string, caption: unknown): string => {
    const c = richCaption(caption);
    return c ? `${head} ${c}` : head;
};

const withCredit = (t: string, credit: unknown): string => {
    const cr = richText(credit);
    return cr ? `${t} — ${cr}` : t;
};

const quoteLines = (t: string): string => (t ? '> ' + t.split('\n').join('\n> ') : '');

function richBlocksText(blocks: unknown): string {
    return arr(blocks)
        .map(richBlockText)
        .filter(t => t.trim() !== '')
        .join('\n');
}

function richBlockText(block: unknown): string {
    const b = obj(block) || {};
    switch (b.type) {
        case 'paragraph':
        case 'heading':
        case 'pre':
        case 'footer':
            return richText(b.text);
        case 'pullquote':
            return withCredit(richText(b.text), b.credit);
        case 'mathematical_expression':
            return str(b.expression);
        case 'list':
            return arr(b.items)
                .map(item => {
                    const it = obj(item) || {};
                    const box = it.has_checkbox ? (it.is_checked ? '[x] ' : '[ ] ') : '';
                    return `${str(it.label) || '-'} ${box}${richBlocksText(it.blocks)}`;
                })
                .join('\n');
        case 'blockquote':
        case 'expandable_blockquote':
            return withCredit(quoteLines(richBlocksText(b.blocks)), b.credit);
        case 'collage':
        case 'slideshow': {
            const c = richCaption(b.caption);
            const t = richBlocksText(b.blocks);
            return c ? `${t}\n${c}`.trim() : t;
        }
        case 'table': {
            const out: string[] = [];
            const c = richCaption(b.caption);
            if (c) out.push(c);
            for (const row of arr(b.cells)) out.push(arr(row).map(cell => richText(obj(cell)?.text)).join(' | '));
            return out.join('\n');
        }
        case 'details':
            return `${richText(b.summary)}\n${richBlocksText(b.blocks)}`.trim();
        case 'map':
            return withCaption('[map]', b.caption);
        case 'photo':
            return withCaption('[photo]', b.caption);
        case 'video':
            return withCaption('[video]', b.caption);
        case 'animation':
            return withCaption('[animation]', b.caption);
        case 'audio':
            return withCaption('[audio]', b.caption);
        case 'voice_note':
            return withCaption('[voice]', b.caption);
        case 'document': {
            const name = str(obj(b.document)?.file_name);
            return withCaption(name ? `[file: ${name}]` : '[file]', b.caption);
        }
    }
    // divider, anchor, buttons, thinking, and block types added later: their text if they have one.
    return richText(b.text);
}

/** A RichMessage as plain text: one line per block. */
export function richMessageText(rich: unknown): string {
    return richBlocksText(obj(rich)?.blocks).trim();
}

/** Sets msg.text to the plain text of msg.rich_message when the message has neither text nor caption; reply_to_message likewise. */
export function withRichText(msg: unknown): void {
    const m = obj(msg);
    for (const o of [m, obj(m?.reply_to_message)]) {
        if (!o || str(o.text) || str(o.caption)) continue;
        const t = richMessageText(o.rich_message);
        if (t) o.text = t;
    }
}
