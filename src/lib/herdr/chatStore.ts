// One agent pane's conversation: a page of history, older pages on demand,
// and live items from /ws/herdr/chat. A port of the iOS AgentChatModel.

/* eslint-disable @typescript-eslint/no-explicit-any */
import type { HerdrBackend } from './backend';
import { parseAgentSettings, parseChatItem, parseChatPage, parseQueued, type HerdrAgentSettings, type HerdrChatItem, type HerdrQueuedMessage } from './models';

export type ChatPhase =
    | { kind: 'loading' }
    | { kind: 'ready' }
    /** The pane has no transcript Alma can read (another agent, or none yet). */
    | { kind: 'unavailable'; code: string }
    | { kind: 'failed'; message: string };

export interface ChatState {
    items: HerdrChatItem[];
    phase: ChatPhase;
    loadingOlder: boolean;
    hasOlder: boolean;
    /** Bumped when new items arrive at the bottom, so the view can follow. */
    appendCount: number;
    /** Sent while the agent works, not taken in yet. */
    queued: HerdrQueuedMessage[];
    /** Model, effort, folder and the like, as the transcript says; null when the computer doesn't say. */
    settings: HerdrAgentSettings | null;
    /** The home folder of the computer the agent runs on, to show its folder with `~`. */
    home: string | null;
}

const sleep = (ms: number, signal: AbortSignal) =>
    new Promise<void>(resolve => {
        const t = setTimeout(resolve, ms);
        signal.addEventListener('abort', () => (clearTimeout(t), resolve()), { once: true });
    });

export class ChatStore {
    private state: ChatState = {
        items: [],
        phase: { kind: 'loading' },
        loadingOlder: false,
        hasOlder: false,
        appendCount: 0,
        queued: [],
        settings: null,
        home: null,
    };
    private listeners = new Set<() => void>();
    private index = new Map<string, number>();
    private startIndex = 0;
    private end = 0;
    /** The pane moved to another session: the next load starts over. */
    private mustReplace = true;
    /** The session the items on screen are from, as the computer said. */
    private sessionID: string | null = null;
    /** Bumped when the history starts over, so an older page asked for before it is dropped. */
    private generation = 0;
    private nudges = 0;
    private abort: AbortController | null = null;

    constructor(
        readonly backend: HerdrBackend,
        readonly paneID: string
    ) {}

    getState = (): ChatState => this.state;

    subscribe = (fn: () => void): (() => void) => {
        this.listeners.add(fn);
        return () => this.listeners.delete(fn);
    };

    private set(patch: Partial<ChatState>): void {
        this.state = { ...this.state, ...patch, hasOlder: this.startIndex > 0 };
        for (const fn of this.listeners) fn();
    }

    start(): void {
        if (this.abort) return;
        this.abort = new AbortController();
        void this.run(this.abort.signal);
    }

    stop(): void {
        this.abort?.abort();
        this.abort = null;
    }

    /** Something about the pane changed (its session, its status, a message sent) that may mean a transcript now exists. */
    nudge(): void {
        this.nudges++;
    }

    private async run(signal: AbortSignal): Promise<void> {
        while (!signal.aborted) {
            await this.loadLatest(signal);
            if (signal.aborted) return;
            // A new chat has no transcript until its first message: keep
            // asking, so what is sent next shows without leaving the chat.
            if (this.state.phase.kind === 'unavailable') {
                await this.waitForNudge(signal);
                continue;
            }
            if (this.state.phase.kind !== 'ready') {
                await sleep(2000, signal);
                continue;
            }
            const changed = await this.follow(signal);
            if (changed) this.mustReplace = true;
            else await sleep(1000, signal);
        }
    }

    private async waitForNudge(signal: AbortSignal): Promise<void> {
        const seen = this.nudges;
        for (let i = 0; i < 30 && this.nudges === seen && !signal.aborted; i++) await sleep(500, signal);
        // The transcript file lands a moment after the status turns.
        if (this.nudges !== seen) await sleep(400, signal);
    }

    private chatPath(before?: number): string {
        const q = new URLSearchParams({ pane: this.paneID, limit: '60' });
        if (before !== undefined) q.set('before', String(before));
        return `/api/herdr/chat?${q}`;
    }

    private async loadLatest(signal: AbortSignal): Promise<void> {
        try {
            const r = await this.backend.get(this.chatPath(), signal);
            const code = r.json?.error?.code;
            if (typeof code === 'string') {
                // The pane has no conversation to show now (its agent quit, or
                // a new one hasn't written its first line). The old session's
                // messages stayed on screen, under the new agent the terminal
                // showed, until it wrote something (X: duoyuli_x); a reading
                // error is the same session, still worth showing.
                if (code === 'read_failed') this.set({ phase: { kind: 'unavailable', code } });
                else this.startOver({ phase: { kind: 'unavailable', code }, settings: null });
                return;
            }
            const page = parseChatPage(r.json?.page);
            if (!page) {
                if (this.state.items.length === 0) this.set({ phase: { kind: 'failed', message: `The computer answered with HTTP ${r.status}.` } });
                return;
            }
            // Another session than the one on screen, though no stream said
            // so (the link dropped while the pane moved on): merged, the new
            // session's page sat below the old one's whole talk.
            const session = typeof r.json?.session_id === 'string' && r.json.session_id ? r.json.session_id : null;
            if (session && this.sessionID && session !== this.sessionID) this.mustReplace = true;
            if (session) this.sessionID = session;
            let items = this.state.items;
            let appendCount = this.state.appendCount;
            if (this.mustReplace || items.length === 0) {
                items = this.indexed(page.items);
                this.startIndex = page.start;
                // Another session is another file: following it from the old
                // file's offset replayed its history at the bottom of the chat.
                this.end = page.end;
                this.generation++;
                this.mustReplace = false;
            } else {
                // A link that dropped and came back: what is on screen stays,
                // and what arrived meanwhile joins it.
                const before = items.length;
                items = this.upserted(items, page.items);
                if (items.length !== before) appendCount++;
                this.end = Math.max(this.end, page.end);
            }
            this.set({
                items,
                appendCount,
                queued: parseQueued(r.json?.queued),
                settings: parseAgentSettings(r.json?.settings),
                home: typeof r.json?.home === 'string' && r.json.home ? r.json.home : null,
                phase: { kind: 'ready' },
            });
        } catch (e) {
            if (signal.aborted) return;
            if (this.state.items.length === 0) this.set({ phase: { kind: 'failed', message: e instanceof Error ? e.message : String(e) } });
        }
    }

    /** Follows the transcript until the socket closes; true when the pane moved to another session. */
    private follow(signal: AbortSignal): Promise<boolean> {
        return new Promise(resolve => {
            const q = new URLSearchParams({ pane: this.paneID, from: String(this.end) });
            let ws: WebSocket;
            try {
                ws = this.backend.socket(`/ws/herdr/chat?${q}`);
            } catch {
                resolve(false);
                return;
            }
            let changed = false;
            const onAbort = () => ws.close();
            signal.addEventListener('abort', onAbort, { once: true });
            ws.onmessage = e => {
                let j: any;
                try {
                    j = JSON.parse(String(e.data));
                } catch {
                    return;
                }
                switch (j?.type) {
                    case 'items': {
                        const fresh = (Array.isArray(j.items) ? j.items : []).map(parseChatItem).filter(Boolean) as HerdrChatItem[];
                        if (typeof j.end === 'number') this.end = j.end;
                        if (fresh.length) this.set({ items: this.upserted(this.state.items, fresh), appendCount: this.state.appendCount + 1 });
                        break;
                    }
                    case 'queued':
                        this.set({ queued: parseQueued(j.queued) });
                        break;
                    case 'settings':
                        this.set({ settings: parseAgentSettings(j.settings) });
                        break;
                    case 'session_changed':
                        changed = true;
                        ws.close();
                        break;
                }
            };
            ws.onerror = () => ws.close();
            ws.onclose = () => {
                signal.removeEventListener('abort', onAbort);
                resolve(changed);
            };
        });
    }

    /** Nothing on screen any more: the next page is a new start. */
    private startOver(patch: Partial<ChatState>): void {
        this.mustReplace = true;
        this.sessionID = null;
        this.generation++;
        this.startIndex = 0;
        this.end = 0;
        this.set({ ...patch, items: this.indexed([]), queued: [] });
    }

    async loadOlder(): Promise<void> {
        if (this.startIndex <= 0 || this.state.loadingOlder) return;
        this.set({ loadingOlder: true });
        const generation = this.generation;
        try {
            const r = await this.backend.get(this.chatPath(this.startIndex));
            const page = parseChatPage(r.json?.page);
            // The pane moved to another session meanwhile: this page is the old one's.
            if (!page || generation !== this.generation) return;
            const fresh = page.items.filter(i => !this.index.has(i.id));
            this.startIndex = page.start;
            this.set({ items: this.indexed([...fresh, ...this.state.items]) });
        } catch {
            /* the button stays for another try */
        } finally {
            this.set({ loadingOlder: false });
        }
    }

    private indexed(list: HerdrChatItem[]): HerdrChatItem[] {
        this.index = new Map(list.map((item, i) => [item.id, i]));
        return list;
    }

    private upserted(current: HerdrChatItem[], fresh: HerdrChatItem[]): HerdrChatItem[] {
        const items = current.slice();
        for (const item of fresh) {
            const i = this.index.get(item.id);
            if (i !== undefined) items[i] = item;
            else {
                this.index.set(item.id, items.length);
                items.push(item);
            }
        }
        return items;
    }
}
