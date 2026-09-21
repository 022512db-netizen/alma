/**
 * Split pairings: which thread a conversation last shared the window with.
 *
 * Dropping thread B beside thread A pairs the two. The pairing belongs to
 * both threads, not to the window: opening A brings B back on the same side,
 * opening B brings A back on the mirrored side, and a reload changes nothing.
 * A thread has at most one partner — the window holds two panes, no more —
 * so pairing it anew replaces whatever it (and its new partner) had before.
 * Closing the split forgets the pairing on both ends.
 */
import type { ChatSplitSide } from '@/lib/chatSplit';

export interface ChatSplitPair {
    /** The thread that opens beside this one. */
    partnerId: string;
    /** Where the partner sits, from this thread's point of view. */
    side: ChatSplitSide;
    /** Fraction of the split axis this thread's pane takes, when the divider was moved. */
    ratio?: number;
}

export type ChatSplitPairs = Readonly<Record<string, ChatSplitPair>>;

export const CHAT_SPLIT_PAIRS_STORAGE_KEY = 'alma:chat-split-pairs';

/** The partner's view of the same split. */
export function mirrorSplitSide(side: ChatSplitSide): ChatSplitSide {
    switch (side) {
        case 'left':
            return 'right';
        case 'right':
            return 'left';
        case 'bottom':
            return 'top';
        case 'top':
            return 'bottom';
    }
}

const SIDES: ReadonlySet<string> = new Set<ChatSplitSide>(['left', 'right', 'bottom', 'top']);

function isPair(value: unknown): value is ChatSplitPair {
    if (!value || typeof value !== 'object') return false;
    const v = value as Record<string, unknown>;
    if (typeof v.partnerId !== 'string' || !v.partnerId) return false;
    if (typeof v.side !== 'string' || !SIDES.has(v.side)) return false;
    return v.ratio === undefined || (typeof v.ratio === 'number' && Number.isFinite(v.ratio));
}

/** Parse a stored map, dropping anything malformed and any one-sided entry. */
export function parseChatSplitPairs(raw: string | null | undefined): ChatSplitPairs {
    if (!raw) return {};
    let parsed: unknown;
    try {
        parsed = JSON.parse(raw);
    } catch {
        return {};
    }
    if (!parsed || typeof parsed !== 'object') return {};
    const candidate = parsed as Record<string, unknown>;
    const out: Record<string, ChatSplitPair> = {};
    for (const [id, value] of Object.entries(candidate)) {
        if (!isPair(value) || value.partnerId === id) continue;
        const back = candidate[value.partnerId];
        if (!isPair(back) || back.partnerId !== id) continue;
        out[id] = value;
    }
    return out;
}

/** Pair `a` with `b`, `b` sitting on `side` of `a`. Both lose any previous partner. */
export function pairThreads(pairs: ChatSplitPairs, a: string, b: string, side: ChatSplitSide): ChatSplitPairs {
    if (!a || !b || a === b) return pairs;
    const current = pairs[a];
    if (current && current.partnerId === b && current.side === side && pairs[b]?.partnerId === a) return pairs;
    const next = { ...unpairThread(unpairThread(pairs, a), b) } as Record<string, ChatSplitPair>;
    // Keep a remembered divider position when the same two threads re-pair.
    const ratio = current?.partnerId === b ? current.ratio : undefined;
    next[a] = { partnerId: b, side, ...(ratio !== undefined ? { ratio } : {}) };
    next[b] = { partnerId: a, side: mirrorSplitSide(side), ...(ratio !== undefined ? { ratio: 1 - ratio } : {}) };
    return next;
}

/** Forget `id`'s pairing, on both ends. No-op when it has none. */
export function unpairThread(pairs: ChatSplitPairs, id: string): ChatSplitPairs {
    const pair = pairs[id];
    if (!pair) return pairs;
    const next = { ...pairs } as Record<string, ChatSplitPair>;
    delete next[id];
    if (next[pair.partnerId]?.partnerId === id) delete next[pair.partnerId];
    return next;
}

/** Remember where the divider rests: `ratio` is the share `id`'s pane takes. */
export function setPairRatio(pairs: ChatSplitPairs, id: string, ratio: number): ChatSplitPairs {
    const pair = pairs[id];
    if (!pair || !Number.isFinite(ratio)) return pairs;
    const back = pairs[pair.partnerId];
    if (pair.ratio === ratio) return pairs;
    const next = { ...pairs } as Record<string, ChatSplitPair>;
    next[id] = { ...pair, ratio };
    if (back?.partnerId === id) next[pair.partnerId] = { ...back, ratio: 1 - ratio };
    return next;
}

// ---------------------------------------------------------------------------
// Process-wide store over localStorage, subscribable from React.

type Listener = () => void;

export interface ChatSplitPairStore {
    get(): ChatSplitPairs;
    set(next: ChatSplitPairs): void;
    subscribe(listener: Listener): () => void;
}

export function createChatSplitPairStore(storage: Storage | null): ChatSplitPairStore {
    let pairs: ChatSplitPairs = parseChatSplitPairs(safeRead(storage));
    const listeners = new Set<Listener>();
    return {
        get: () => pairs,
        set(next) {
            if (next === pairs) return;
            pairs = next;
            try {
                if (Object.keys(next).length === 0) storage?.removeItem(CHAT_SPLIT_PAIRS_STORAGE_KEY);
                else storage?.setItem(CHAT_SPLIT_PAIRS_STORAGE_KEY, JSON.stringify(next));
            } catch {
                // Storage full or unavailable: the pairing still holds for this session.
            }
            for (const listener of listeners) listener();
        },
        subscribe(listener) {
            listeners.add(listener);
            return () => {
                listeners.delete(listener);
            };
        },
    };
}

function safeRead(storage: Storage | null): string | null {
    try {
        return storage?.getItem(CHAT_SPLIT_PAIRS_STORAGE_KEY) ?? null;
    } catch {
        return null;
    }
}

let defaultStore: ChatSplitPairStore | null = null;
export function getChatSplitPairStore(): ChatSplitPairStore {
    if (!defaultStore) {
        let storage: Storage | null = null;
        try {
            storage = typeof window !== 'undefined' ? window.localStorage : null;
        } catch {
            storage = null;
        }
        defaultStore = createChatSplitPairStore(storage);
    }
    return defaultStore;
}
