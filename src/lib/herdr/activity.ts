// When each conversation on a host last moved, and which ones the user has
// read since. herdr's snapshot carries no times, so a conversation's time is
// its transcript's last item, and after that the moment its status changed.
// Kept per host in localStorage, so the list is in order before the first
// fetch comes back.

import { useSyncExternalStore } from 'react';
import type { AgentsStore } from './agentsStore';
import {
    conversationTitle,
    paneHasChat,
    parseChatItem,
    primaryPane,
    stableSorted,
    type AgentStatus,
    type HerdrPane,
    type HerdrSnapshot,
    type HerdrTab,
} from './models';

export interface ActivityState {
    /** When each pane last moved, in ms; missing when nothing says. */
    times: Record<string, number>;
    /** When the user last looked at each pane. */
    seen: Record<string, number>;
    /** When this computer was first followed: nothing before it counts as unread. */
    baseline: number;
}

const storageKey = (host: string) => `alma.herdr.activity.${host}`;

function numbers(v: unknown): Record<string, number> {
    const out: Record<string, number> = {};
    if (v && typeof v === 'object') for (const [k, n] of Object.entries(v)) if (typeof n === 'number' && Number.isFinite(n)) out[k] = n;
    return out;
}

function load(host: string): ActivityState {
    try {
        const j = JSON.parse(localStorage.getItem(storageKey(host)) ?? 'null');
        if (j && typeof j.baseline === 'number') return { times: numbers(j.times), seen: numbers(j.seen), baseline: j.baseline };
    } catch {
        /* starts over */
    }
    return { times: {}, seen: {}, baseline: Date.now() };
}

const FETCHES = 3;

export class HerdrActivity {
    private state: ActivityState;
    private listeners = new Set<() => void>();
    private statuses = new Map<string, AgentStatus>();
    /** The session each pane's time was last read for. */
    private fetched = new Map<string, string | null>();
    private queue: string[] = [];
    private running = 0;
    private lastSnapshot: HerdrSnapshot | null = null;

    constructor(private readonly store: AgentsStore) {
        this.state = load(store.backend.hostId);
        this.save();
        store.subscribe(() => this.sync());
        this.sync();
    }

    getState = (): ActivityState => this.state;

    subscribe = (fn: () => void): (() => void) => {
        this.listeners.add(fn);
        return () => this.listeners.delete(fn);
    };

    private set(patch: Partial<ActivityState>): void {
        this.state = { ...this.state, ...patch };
        this.save();
        for (const fn of this.listeners) fn();
    }

    private save(): void {
        try {
            localStorage.setItem(storageKey(this.store.backend.hostId), JSON.stringify(this.state));
        } catch {
            /* this window only */
        }
    }

    private sync(): void {
        const s = this.store.getState();
        if (!s.live || s.snapshot === this.lastSnapshot) return;
        this.lastSnapshot = s.snapshot;
        const now = Date.now();
        const ids = new Set(s.snapshot.panes.map(p => p.id));
        let times = this.state.times;
        let changed = false;
        for (const p of s.snapshot.panes) {
            const before = this.statuses.get(p.id);
            this.statuses.set(p.id, p.agentStatus);
            if (before !== undefined && before !== p.agentStatus) {
                times = { ...times, [p.id]: now };
                changed = true;
            }
            if (p.agent && paneHasChat(p) && this.fetched.get(p.id) !== p.sessionID) {
                this.fetched.set(p.id, p.sessionID);
                this.queue.push(p.id);
            }
        }
        // Closed panes are forgotten, so the stored map stays the size of the host.
        const gone = (r: Record<string, number>) => Object.keys(r).some(id => !ids.has(id));
        const keep = (r: Record<string, number>) => Object.fromEntries(Object.entries(r).filter(([id]) => ids.has(id)));
        if (gone(times)) times = keep(times);
        const seen = gone(this.state.seen) ? keep(this.state.seen) : this.state.seen;
        if (changed || times !== this.state.times || seen !== this.state.seen) this.set({ times, seen });
        this.pump();
    }

    private pump(): void {
        while (this.running < FETCHES && this.queue.length) {
            const id = this.queue.shift()!;
            this.running++;
            void this.readTime(id).finally(() => {
                this.running--;
                this.pump();
            });
        }
    }

    private async readTime(id: string): Promise<void> {
        try {
            const r = await this.store.backend.get(`/api/herdr/chat?${new URLSearchParams({ pane: id, limit: '1' })}`);
            const items: unknown = r.json?.page?.items;
            const last = Array.isArray(items) && items.length ? parseChatItem(items[items.length - 1]) : null;
            const t = last?.time?.getTime();
            // A status change seen here is newer than anything the transcript says.
            if (t && t > (this.state.times[id] ?? 0)) this.set({ times: { ...this.state.times, [id]: Math.min(t, Date.now()) } });
        } catch {
            this.fetched.delete(id);
        }
    }

    /** The user is looking at `paneID` now. */
    markSeen(paneID: string): void {
        const at = Math.max(Date.now(), this.state.times[paneID] ?? 0);
        if ((this.state.seen[paneID] ?? 0) >= at) return;
        this.set({ seen: { ...this.state.seen, [paneID]: at } });
    }
}

const activities = new WeakMap<AgentsStore, HerdrActivity>();

export function activityFor(store: AgentsStore): HerdrActivity {
    let a = activities.get(store);
    if (!a) activities.set(store, (a = new HerdrActivity(store)));
    return a;
}

const EMPTY_SUBSCRIBE = () => () => {};
const NO_STATE = () => null;

export function useActivity(store: AgentsStore | null): ActivityState | null {
    const a = store ? activityFor(store) : null;
    return useSyncExternalStore(a?.subscribe ?? EMPTY_SUBSCRIBE, a?.getState ?? NO_STATE);
}

/** Finished since the user last looked. */
export function isUnread(a: ActivityState | null, p: HerdrPane): boolean {
    if (!a || p.agent === null || p.agentStatus !== 'done') return false;
    const t = a.times[p.id];
    return t !== undefined && t > Math.max(a.seen[p.id] ?? 0, a.baseline);
}

/** Conversations that ask something or have news: one per tab. */
export function attentionCount(s: HerdrSnapshot, a: ActivityState | null): number {
    let n = 0;
    for (const tab of s.tabs) {
        const p = primaryPane(s, tab);
        if (p?.agent && (p.agentStatus === 'blocked' || isUnread(a, p))) n++;
    }
    return n;
}

export interface Conversation {
    tab: HerdrTab;
    pane: HerdrPane;
    title: string;
    /** When it last moved; null when nothing says. */
    time: number | null;
    unread: boolean;
}

/** Asking first, then working, then the most recent. */
const rank = (p: HerdrPane) => (p.agent === null ? 2 : p.agentStatus === 'blocked' ? 0 : p.agentStatus === 'working' ? 1 : 2);

/** A host's conversations, one per tab, in the order the list shows them; `workspaceID` narrows to one project. */
export function conversations(s: HerdrSnapshot, a: ActivityState | null, workspaceID: string | null): Conversation[] {
    const list: Conversation[] = [];
    for (const tab of s.tabs) {
        if (workspaceID && tab.workspaceID !== workspaceID) continue;
        const pane = primaryPane(s, tab);
        if (!pane) continue;
        list.push({ tab, pane, title: conversationTitle(s, pane), time: a?.times[pane.id] ?? null, unread: isUnread(a, pane) });
    }
    return stableSorted(list, (x, y) => {
        const rx = rank(x.pane);
        const ry = rank(y.pane);
        if (rx !== ry) return rx < ry;
        return (x.time ?? -1) > (y.time ?? -1);
    });
}
