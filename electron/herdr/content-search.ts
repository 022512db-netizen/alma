// Searching the chats' own words: what the user and the agent said in each
// pane's session, for the agents lists' search. The text of each session
// file is kept until the file changes, so typing a query reads nothing.

import type { HerdrChatItem } from './transcript';

/** A chat a query finds by what was said in it, and where. */
export interface ChatContentHit {
    pane: string;
    /** The message around the first word of the query, on one line. */
    snippet: string;
}

const MESSAGE_CAP = 4000;

/** Lower case, without accents, so "cafe" finds "Café". */
export function fold(text: string): string {
    return text.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase();
}

/** The user's and the agent's messages, oldest first, each on one line. */
export function chatMessages(items: HerdrChatItem[]): string[] {
    const out: string[] = [];
    for (const item of items) {
        if ((item.kind !== 'user' && item.kind !== 'assistant') || !item.text) continue;
        const line = item.text.replace(/\s+/g, ' ').trim();
        if (line) out.push(line.length > MESSAGE_CAP ? line.slice(0, MESSAGE_CAP) : line);
    }
    return out;
}

/**
 * The newest message holding every word of the query, as a snippet around
 * the first of them; null when no message does. Folding keeps the length
 * of most text, and where it doesn't the snippet starts at the message.
 */
export function findInMessages(messages: string[], query: string, width = 90): string | null {
    const terms = fold(query).split(/\s+/).filter(Boolean);
    if (terms.length === 0) return null;
    for (let i = messages.length - 1; i >= 0; i--) {
        const text = messages[i];
        const folded = fold(text);
        if (!terms.every(t => folded.includes(t))) continue;
        const at = folded.length === text.length ? folded.indexOf(terms[0]) : 0;
        const start = Math.max(0, at - Math.floor(width / 3));
        const end = Math.min(text.length, start + width);
        return (start > 0 ? '…' : '') + text.slice(start, end).trim() + (end < text.length ? '…' : '');
    }
    return null;
}

/** Each session file's messages, read again only when the file changed. */
export class ChatTextIndex {
    private files = new Map<string, { mtime: number; size: number; messages: string[] }>();

    messages(path: string, mtime: number, size: number, read: () => HerdrChatItem[]): string[] {
        const had = this.files.get(path);
        if (had && had.mtime === mtime && had.size === size) return had.messages;
        const messages = chatMessages(read());
        this.files.set(path, { mtime, size, messages });
        return messages;
    }

    /** Forgets the files not among `paths`: chats closed since. */
    keep(paths: Set<string>): void {
        for (const p of this.files.keys()) if (!paths.has(p)) this.files.delete(p);
    }
}
