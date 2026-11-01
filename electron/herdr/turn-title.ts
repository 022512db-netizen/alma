/**
 * A title for the turn an agent just finished or stopped in, for the phone's
 * notification.
 *
 * Claude Code, pi and Codex name a session once, from its first message, and
 * keep that name as the terminal title however far the session has moved
 * on. A notification is about the latest turn, so it is named from that
 * turn: the user's last message and what the agent said back, summarized by
 * the tool model. Each turn is summarized once; a second alert in the same
 * turn (finished, then a question) reuses the name.
 */

import type { HerdrChatItem } from './transcript';

/** Turns the text of one turn into a short title, or null when it can't. */
export type TurnSummarizer = (turn: string) => Promise<string | null>;

/** How long a notification waits for its title before going out with the terminal's. */
export const TURN_TITLE_TIMEOUT_MS = 6_000;
const USER_CHARS = 1_200;
const REPLY_CHARS = 800;
const CACHE_SIZE = 64;

export interface LatestTurn {
    /** The user message that began the turn: the cache key. */
    id: string;
    text: string;
}

/** The latest turn in `items`: its user message and the agent's last words after it. */
export function latestTurn(items: HerdrChatItem[]): LatestTurn | null {
    let u = -1;
    for (let i = items.length - 1; i >= 0; i--) {
        if (items[i].kind === 'user' && items[i].text?.trim()) {
            u = i;
            break;
        }
    }
    if (u < 0) return null;
    // Messages sent in a row (or absorbed mid-turn) are one ask.
    let first = u;
    while (first > 0 && items[first - 1].kind === 'user' && items[first - 1].text?.trim()) first--;
    const asked = items
        .slice(first, u + 1)
        .map(i => i.text!.trim())
        .join('\n\n');
    const reply =
        [...items.slice(u + 1)]
            .reverse()
            .find(i => i.kind === 'assistant' && i.text?.trim())
            ?.text?.trim() ?? '';
    const text = [`User: ${clip(asked, USER_CHARS)}`, reply ? `Agent: ${clip(reply, REPLY_CHARS)}` : ''].filter(Boolean).join('\n\n');
    return { id: items[first].id, text };
}

/** Cleans a model's answer into a one-line title, or null when nothing usable is left. */
export function cleanTitle(raw: string | null | undefined): string | null {
    if (!raw) return null;
    const line =
        raw
            .split('\n')
            .map(l => l.trim())
            .find(Boolean) ?? '';
    const t = line
        .replace(/^(title|标题)\s*[:：]\s*/i, '')
        .replace(/^["'“”‘’「」`*#\s]+|["'“”‘’「」`*\s.。]+$/g, '')
        .trim();
    if (!t || t.length > 80) return null;
    return t;
}

export class TurnTitles {
    private readonly cache = new Map<string, string>();
    private readonly pending = new Map<string, Promise<string | null>>();

    constructor(
        private readonly summarize: TurnSummarizer,
        private readonly timeoutMs = TURN_TITLE_TIMEOUT_MS
    ) {}

    /** The title of `turn` in `session`, or null when the model is unavailable, fails or is too slow. */
    async titleOf(session: string, turn: LatestTurn, timeoutMs = this.timeoutMs): Promise<string | null> {
        const key = `${session}\u0000${turn.id}`;
        const hit = this.cache.get(key);
        if (hit) return hit;
        let p = this.pending.get(key);
        if (!p) {
            p = this.summarize(turn.text)
                .then(cleanTitle)
                .catch(err => {
                    console.warn(`[herdr] summarizing a turn failed: ${err}`);
                    return null;
                })
                .then(title => {
                    this.pending.delete(key);
                    if (title) {
                        this.cache.set(key, title);
                        if (this.cache.size > CACHE_SIZE) this.cache.delete(this.cache.keys().next().value!);
                    }
                    return title;
                });
            this.pending.set(key, p);
        }
        // A slow model doesn't hold the notification; a later alert in this turn gets the name.
        let timer: ReturnType<typeof setTimeout> | undefined;
        const late = new Promise<null>(resolve => (timer = setTimeout(() => resolve(null), timeoutMs)));
        try {
            return await Promise.race([p, late]);
        } finally {
            clearTimeout(timer);
        }
    }
}

function clip(s: string, n: number): string {
    return s.length > n ? `${s.slice(0, n)}…` : s;
}
