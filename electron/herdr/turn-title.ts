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

import fs from 'fs';
import path from 'path';
import type { HerdrChatItem } from './transcript';
import { unquoteTitle } from '../title-quotes';

/** Turns the text of one turn into a short title, or null when it can't. */
export type TurnSummarizer = (turn: string) => Promise<string | null>;

/** How long a notification waits for its title before going out with the terminal's. */
export const TURN_TITLE_TIMEOUT_MS = 6_000;
const USER_CHARS = 1_200;
const REPLY_CHARS = 800;
/** Titles kept, in memory and in the file: enough for every pane of a busy desk. */
const CACHE_SIZE = 500;
/** How many turns are summarized at once; the rest wait their turn. */
export const TURN_TITLE_CONCURRENCY = 2;
const SAVE_DELAY_MS = 1_000;

export interface LatestTurn {
    /** The user message that began the turn: the cache key. */
    id: string;
    text: string;
    /** What the user asked in it, as they wrote it. */
    asked: string;
}

/**
 * Messages Alma itself types into a herdr chat for lead mode (lead/hook.ts's
 * on/off note, lead/core.ts's thread reports). They come in as the user's,
 * but they are not what the conversation is about: a tab named after them
 * read "Lead mode is off for this conversation: you can do t…" once lead
 * mode was switched off (Discord: Lifesign).
 */
export function isAlmaNote(text: string | null | undefined): boolean {
    const t = text?.trimStart() ?? '';
    return t.startsWith('<lead-report>') || /^Lead mode is (on|off) for this conversation\b/.test(t);
}

/** `items` without Alma's own notes and what the agent said back to them. */
function withoutAlmaNotes(items: HerdrChatItem[]): HerdrChatItem[] {
    const out: HerdrChatItem[] = [];
    let skipping = false;
    for (const it of items) {
        if (it.kind === 'user' && it.text?.trim()) skipping = isAlmaNote(it.text);
        if (!skipping) out.push(it);
    }
    return out;
}

/** The latest turn in `items`: its user message and the agent's last words after it. */
export function latestTurn(all: HerdrChatItem[]): LatestTurn | null {
    const items = withoutAlmaNotes(all);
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
    return { id: items[first].id, text, asked };
}

const LATEST_TURN_FIRST_WANT = 60;
const LATEST_TURN_STEP_WANT = 256;
const LATEST_TURN_MAX_PAGES = 16;

export interface TranscriptTailReader {
    readBefore(end: number, want: number): { items: HerdrChatItem[]; start: number; end: number };
}

/**
 * Finds the latest non-note turn in `transcript`. A single tail read of 60
 * items (~480 KB) covers short turns; a tool-heavy turn can write megabytes
 * of tool calls and results after the user's message, so keep stepping
 * backwards until a real user ask turns up (or the file/page budget ends).
 */
export function readLatestTurn(
    transcript: TranscriptTailReader,
    firstWant = LATEST_TURN_FIRST_WANT,
    stepWant = LATEST_TURN_STEP_WANT,
    maxPages = LATEST_TURN_MAX_PAGES
): LatestTurn | null {
    let end = -1;
    let tailReply = '';
    for (let pageNo = 0; pageNo < maxPages; pageNo++) {
        const want = pageNo === 0 ? firstWant : stepWant;
        const page = transcript.readBefore(end, want);
        const items = page.items;
        let u = -1;
        for (let i = items.length - 1; i >= 0; i--) {
            const it = items[i];
            if (it.kind === 'user' && it.text?.trim()) {
                if (isAlmaNote(it.text)) {
                    // Replies after an Alma lead-mode note belong to that note.
                    tailReply = '';
                    continue;
                }
                u = i;
                break;
            }
            if (!tailReply && it.kind === 'assistant' && it.text?.trim()) {
                tailReply = it.text.trim();
            }
        }
        if (u >= 0) {
            let first = u;
            while (first > 0 && items[first - 1].kind === 'user' && items[first - 1].text?.trim() && !isAlmaNote(items[first - 1].text)) {
                first--;
            }
            let asks = items.slice(first, u + 1).map(i => ({ id: i.id, text: i.text!.trim() }));
            let curStart = page.start;
            for (let extra = pageNo + 1; first === 0 && curStart > 0 && extra < maxPages; extra++) {
                const prev = transcript.readBefore(curStart, stepWant);
                if (prev.start >= curStart) break;
                const pi = prev.items;
                let k = pi.length;
                while (k > 0 && pi[k - 1].kind === 'user' && pi[k - 1].text?.trim() && !isAlmaNote(pi[k - 1].text)) {
                    k--;
                }
                if (k < pi.length) {
                    asks = [...pi.slice(k).map(i => ({ id: i.id, text: i.text!.trim() })), ...asks];
                }
                first = k;
                curStart = prev.start;
                if (k > 0 || pi.length === 0) break;
            }
            const asked = asks.map(a => a.text).join('\n\n');
            const text = [`User: ${clip(asked, USER_CHARS)}`, tailReply ? `Agent: ${clip(tailReply, REPLY_CHARS)}` : ''].filter(Boolean).join('\n\n');
            return { id: asks[0].id, text, asked };
        }
        if (page.start === 0 || (end >= 0 && page.start >= end)) break;
        end = page.start;
    }
    return null;
}

const ASK_TITLE_CHARS = 40;

/**
 * The user's own words as a turn's title, for when no tool model names it
 * (none set, or it failed): the ask's first line that isn't a bare slash
 * command, on one line, clipped. A tab shown as "Tab 2" says nothing about
 * the conversation in it; the ask does.
 */
export function askTitle(asked: string): string | null {
    const line = asked
        .split('\n')
        .map(l => l.replace(/[*_`#>]+/g, ' ').replace(/\s+/g, ' ').trim())
        .find(l => l && !/^\/\S*$/.test(l));
    if (!line) return null;
    const chars = [...line];
    return chars.length > ASK_TITLE_CHARS ? `${chars.slice(0, ASK_TITLE_CHARS).join('').trimEnd()}…` : line;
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
        .replace(/<\/?[a-z][^>]*>/gi, ' ')
        .replace(/^(title|标题)\s*[:：]\s*/i, '')
        .replace(/^[*#\s]+|[*\s.。]+$/g, '')
        .trim();
    // Quotes go only as a pair around the whole title: `"Open in" menu` keeps its term.
    const u = unquoteTitle(t)
        .replace(/[.。]+$/, '')
        .trim();
    if (!u || u.length > 80) return null;
    return u;
}

/**
 * A weak tool model sometimes answers with words that are nowhere in the
 * turn ("行乐<br>" for a turn about a school's back-office workflow). A title
 * has to share something with what was said: a pair of CJK characters, or
 * the start of a Latin word. A title with nothing to check is kept.
 */
export function grounded(title: string | null, turn: string): string | null {
    if (!title) return null;
    const text = turn.toLowerCase();
    const cjk = title.match(/[\p{Script=Han}\p{Script=Hiragana}\p{Script=Katakana}\p{Script=Hangul}]+/gu) ?? [];
    const pairs = cjk.flatMap(run => [...run].slice(1).map((c, i) => [...run][i] + c));
    const words = (title.toLowerCase().match(/[a-z0-9]{4,}/g) ?? []).map(w => w.slice(0, 4));
    if (!pairs.length && !words.length) return title;
    return pairs.some(p => text.includes(p)) || words.some(w => text.includes(w)) ? title : null;
}

/**
 * Names turns with the tool model, a few at a time.
 *
 * Opening Alma with many agent panes used to ask for every pane's title at
 * once: the gateway behind the tool model filled up and the whole wave timed
 * out (HTTP 499), and since titles lived only in memory the next start asked
 * again. Now requests wait their turn (a notification's first), and every
 * title is kept in a file so a restart doesn't ask for it again.
 */
export class TurnTitles {
    private readonly cache = new Map<string, string>();
    private readonly pending = new Map<string, { promise: Promise<string | null>; job: Job | null }>();
    private readonly queue: Job[] = [];
    private running = 0;
    private saveTimer: ReturnType<typeof setTimeout> | null = null;

    constructor(
        private readonly summarize: TurnSummarizer,
        private readonly timeoutMs = TURN_TITLE_TIMEOUT_MS,
        private readonly file: string | null = null,
        private readonly concurrency = TURN_TITLE_CONCURRENCY
    ) {
        if (file) this.load(file);
    }

    /**
     * The title of `turn` in `session`, or null when the model is unavailable,
     * fails or is too slow. A `timeoutMs` of Infinity is background naming:
     * it waits however long the queue is, behind every notification (which
     * waits only `timeoutMs`).
     */
    async titleOf(session: string, turn: Pick<LatestTurn, 'id' | 'text'>, timeoutMs = this.timeoutMs): Promise<string | null> {
        const urgent = Number.isFinite(timeoutMs);
        const key = `${session}\u0000${turn.id}`;
        const hit = this.cache.get(key);
        if (hit) return hit;
        let entry = this.pending.get(key);
        if (!entry) {
            let job: Job | null = null;
            const promise = new Promise<string | null>(resolve => {
                job = { urgent, run: () => this.run(key, turn.text).then(resolve) };
            });
            entry = { promise, job };
            this.pending.set(key, entry);
            this.enqueue(job!);
        } else if (urgent && entry.job && !entry.job.urgent) {
            // A notification now waits on a turn the background queued: it goes first.
            const i = this.queue.indexOf(entry.job);
            if (i >= 0) {
                this.queue.splice(i, 1);
                entry.job.urgent = true;
                this.enqueue(entry.job);
            }
        }
        if (!Number.isFinite(timeoutMs)) return entry.promise;
        // A slow model doesn't hold the notification; a later alert in this turn gets the name.
        let timer: ReturnType<typeof setTimeout> | undefined;
        const late = new Promise<null>(resolve => (timer = setTimeout(() => resolve(null), timeoutMs)));
        try {
            return await Promise.race([entry.promise, late]);
        } finally {
            clearTimeout(timer);
        }
    }

    private enqueue(job: Job): void {
        if (job.urgent) {
            const at = this.queue.findIndex(j => !j.urgent);
            this.queue.splice(at < 0 ? this.queue.length : at, 0, job);
        } else this.queue.push(job);
        this.next();
    }

    private next(): void {
        while (this.running < this.concurrency && this.queue.length) {
            const job = this.queue.shift()!;
            this.running++;
            void job.run().finally(() => {
                this.running--;
                this.next();
            });
        }
    }

    private async run(key: string, text: string): Promise<string | null> {
        const entry = this.pending.get(key);
        if (entry) entry.job = null;
        const title = await this.summarize(text)
            .then(raw => grounded(cleanTitle(raw), text))
            .catch(err => {
                console.warn(`[herdr] summarizing a turn failed: ${err}`);
                return null;
            });
        this.pending.delete(key);
        if (title) {
            this.cache.set(key, title);
            while (this.cache.size > CACHE_SIZE) this.cache.delete(this.cache.keys().next().value!);
            this.scheduleSave();
        }
        return title;
    }

    private load(file: string): void {
        try {
            const saved: unknown = JSON.parse(fs.readFileSync(file, 'utf8'));
            if (!Array.isArray(saved)) return;
            for (const e of saved.slice(-CACHE_SIZE)) {
                if (Array.isArray(e) && typeof e[0] === 'string' && typeof e[1] === 'string' && e[1]) this.cache.set(e[0], e[1]);
            }
        } catch {
            /* nothing named yet */
        }
    }

    private scheduleSave(): void {
        if (!this.file || this.saveTimer) return;
        this.saveTimer = setTimeout(() => {
            this.saveTimer = null;
            this.save();
        }, SAVE_DELAY_MS);
        this.saveTimer.unref?.();
    }

    /** Writes the titles now (tests, and a quit that shouldn't lose the last few). */
    save(): void {
        if (!this.file) return;
        try {
            fs.mkdirSync(path.dirname(this.file), { recursive: true });
            const tmp = `${this.file}.tmp`;
            fs.writeFileSync(tmp, JSON.stringify([...this.cache]));
            fs.renameSync(tmp, this.file);
        } catch (err) {
            console.warn(`[herdr] saving turn titles failed: ${err}`);
        }
    }
}

interface Job {
    urgent: boolean;
    run: () => Promise<void>;
}

function clip(s: string, n: number): string {
    return s.length > n ? `${s.slice(0, n)}…` : s;
}

/**
 * Each agent pane's latest turn title, kept with the session it names. A
 * pane's session changes under it: a pi's `/new` or `/resume`, a new pi run
 * in the same pane, or Alma's guess at an unnamed pi's session corrected.
 * Kept by pane alone, the title of the session before stayed on the tab
 * (and a session with no turn yet never replaced it), so the list named
 * one pi chat after another's talk (X: funnymudpee_1).
 */
export class PaneTurnTitles {
    private readonly titles = new Map<string, { session: string; title: string }>();
    /** The session each agent pane was last seen in, '' for none. */
    private readonly sessions = new Map<string, string>();

    /**
     * Notes the snapshot's agent panes and forgets the rest; returns the
     * panes to name: those seen for the first time or now in another session.
     */
    seen(panes: { pane_id: string; agent?: string | null; agent_session?: { value?: string | null } | null }[]): string[] {
        const agents = panes.filter(p => p.agent);
        const ids = new Set(agents.map(p => p.pane_id));
        for (const id of this.sessions.keys()) if (!ids.has(id)) this.sessions.delete(id);
        for (const id of this.titles.keys()) if (!ids.has(id)) this.titles.delete(id);
        const out: string[] = [];
        for (const p of agents) {
            const session = p.agent_session?.value ?? '';
            if (this.sessions.get(p.pane_id) === session) continue;
            this.sessions.set(p.pane_id, session);
            out.push(p.pane_id);
        }
        return out;
    }

    /** Whether a pane is still among the agent panes last seen. */
    has(paneId: string): boolean {
        return this.sessions.has(paneId);
    }

    /** Keeps `title` as the pane's, for `session`; true when that changed what it shows. */
    set(paneId: string, session: string, title: string): boolean {
        if (!this.sessions.has(paneId)) return false;
        const had = this.titles.get(paneId);
        if (had?.session === session && had.title === title) return false;
        this.titles.set(paneId, { session, title });
        return true;
    }

    /** The pane's title while it is still in the session the title names. */
    get(paneId: string, session: string | null | undefined): string | undefined {
        const t = this.titles.get(paneId);
        return t && session && t.session === session ? t.title : undefined;
    }
}
