import { describe, it, expect, beforeEach } from 'vitest';
import {
    __resetLedgerForTests,
    addTombstone,
    clearPendingReplacement,
    markPendingReplacement,
    applyCacheMetadata,
    findIllegitimatelyLostMessages,
    isActiveNewChatHandshake,
    isFreshThreadEntrySnapshot,
    markLiveWrite,
    mergeMessageIntoThread,
    reconcileSnapshot,
    restoreLostMessages,
} from './threadStateLedger';
import type { ChatMessage, ChatThreadWithMessages } from '@/types/chat';

const msg = (id: string, role: 'user' | 'assistant', overrides: Partial<ChatMessage> = {}): ChatMessage =>
    ({
        id,
        threadId: 't1',
        message: { id, role, parts: [{ type: 'text', text: `text-${id}` }] },
        timestamp: '2026-07-17T00:00:00.000Z',
        createdAt: '2026-07-17T00:00:00.000Z',
        updatedAt: '2026-07-17T00:00:00.000Z',
        metadata: {},
        ...overrides,
    }) as ChatMessage;

const thread = (messages: ChatMessage[], overrides: Partial<ChatThreadWithMessages> = {}): ChatThreadWithMessages =>
    ({
        id: 't1',
        title: 'T',
        messages,
        ...overrides,
    }) as ChatThreadWithMessages;

beforeEach(() => {
    __resetLedgerForTests();
});

describe('applyCacheMetadata (cache patches must never touch the live message list)', () => {
    it('keeps live messages when a stale flag-patched cache snapshot arrives (new-chat vanish bug)', () => {
        // Live state: user1 + streamed assistant1. Cache: frozen pre-warm with only user1.
        const live = thread([msg('user1', 'user'), msg('assistant1', 'assistant')]);
        const staleCache = thread([msg('user1', 'user')], { isGenerating: false } as Partial<ChatThreadWithMessages>);

        const result = applyCacheMetadata(live, staleCache);

        expect(result.messages.map(m => m.id)).toEqual(['user1', 'assistant1']);
        expect(result.isGenerating).toBe(false); // metadata still applied
    });

    it('keeps the whole prior turn when the frozen optimistic pre-warm resurfaces on turn 2 (second-turn wipe bug)', () => {
        // Live: real user1 + assistant1 + optimistic user2. Cache: frozen [optimistic-user1].
        const live = thread([
            msg('user1', 'user'),
            msg('assistant1', 'assistant'),
            msg('optimistic-2', 'user', { metadata: { depth: 2, slotId: 'optimistic-2' } }),
        ]);
        const frozen = thread([msg('optimistic-1', 'user', { metadata: { depth: 0, slotId: 'optimistic-1' } })], {
            isGenerating: true,
        } as Partial<ChatThreadWithMessages>);

        const result = applyCacheMetadata(live, frozen);

        expect(result.messages.map(m => m.id)).toEqual(['user1', 'assistant1', 'optimistic-2']);
    });

    it('adopts the cache copy when there is no live state yet (initial mount)', () => {
        const cached = thread([msg('user1', 'user')]);
        const result = applyCacheMetadata(null, cached);
        expect(result.messages.map(m => m.id)).toEqual(['user1']);
    });
});

describe('thread-entry snapshot fence', () => {
    it('rejects a cached fetch from before navigation and accepts the entry refresh', () => {
        const entryFence = 200;

        expect(isFreshThreadEntrySnapshot('t1', 't1', 199, entryFence)).toBe(false);
        expect(isFreshThreadEntrySnapshot('t1', 't1', 201, entryFence)).toBe(true);
        expect(isFreshThreadEntrySnapshot('other', 't1', 201, entryFence)).toBe(false);
        expect(isFreshThreadEntrySnapshot('t1', 't1', undefined, entryFence)).toBe(false);
    });
});

describe('new-chat handshake exemption is one-shot per navigation', () => {
    // Main.tsx's pre-warm: one optimistic user message flagged fromNewChatPreview.
    const prewarm = () => thread([msg('optimistic-1', 'user', { metadata: { depth: 0, fromNewChatPreview: true } } as Partial<ChatMessage>)]);

    it('honours the handshake for the entry that claims it, across re-renders', () => {
        const entry = 1000;
        expect(isActiveNewChatHandshake('t1', entry, prewarm())).toBe(true);
        // Same navigation re-evaluates many times (every swrThread identity change).
        expect(isActiveNewChatHandshake('t1', entry, prewarm())).toBe(true);
        expect(isActiveNewChatHandshake('t1', entry, prewarm())).toBe(true);
    });

    it('refuses the SAME pre-warm object on a later navigation (the switch-back clobber)', () => {
        expect(isActiveNewChatHandshake('t1', 1000, prewarm())).toBe(true);
        // User navigates away and comes back: new entry fence, same immortal cache
        // object (revalidateIfStale:false means SWR never replaced it). If this
        // returned true, ChatLayout would adopt the 1-message array wholesale AND
        // skip the entry refresh that heals it — older turns vanish and the running
        // turn's reply lands in the previous assistant's slot until reload.
        expect(isActiveNewChatHandshake('t1', 2000, prewarm())).toBe(false);
        expect(isActiveNewChatHandshake('t1', 3000, prewarm())).toBe(false);
    });

    it('is per-thread: one thread claiming a handshake does not exempt another', () => {
        expect(isActiveNewChatHandshake('t1', 1000, prewarm())).toBe(true);
        expect(
            isActiveNewChatHandshake(
                't2',
                2000,
                thread([msg('optimistic-9', 'user', { metadata: { fromNewChatPreview: true } } as Partial<ChatMessage>)], { id: 't2' })
            )
        ).toBe(true);
        // t1's claim is untouched by t2's.
        expect(isActiveNewChatHandshake('t1', 1000, prewarm())).toBe(true);
    });

    it('is false for ordinary cached threads and releases the claim once real data lands', () => {
        expect(isActiveNewChatHandshake('t1', 1000, thread([msg('user1', 'user')]))).toBe(false);
        expect(isActiveNewChatHandshake('t1', 1000, null)).toBe(false);
        expect(isActiveNewChatHandshake(undefined, 1000, prewarm())).toBe(false);

        // Claim, then the pre-warm is superseded by a real fetch → claim released,
        // so a genuinely new handshake for this id can claim again later.
        expect(isActiveNewChatHandshake('t1', 1000, prewarm())).toBe(true);
        expect(isActiveNewChatHandshake('t1', 1000, thread([msg('user1', 'user'), msg('assistant1', 'assistant')]))).toBe(false);
        expect(isActiveNewChatHandshake('t1', 4000, prewarm())).toBe(true);
    });
});

describe('reconcileSnapshot (server fetches with a recency fence)', () => {
    it('keeps messages live-written after the fetch was requested (stale async refetch race)', () => {
        const requestedAt = Date.now() - 1000;
        markLiveWrite('assistant1'); // written now, after the fetch started
        const live = thread([msg('user1', 'user'), msg('assistant1', 'assistant')]);
        const staleFetch = thread([msg('user1', 'user')]);

        const { thread: result } = reconcileSnapshot(live, staleFetch, requestedAt);

        expect(result.messages.map(m => m.id)).toEqual(['user1', 'assistant1']);
    });

    it('prefers the live copy of a message streamed after the fetch started (throttled DB row)', () => {
        const requestedAt = Date.now() - 1000;
        markLiveWrite('assistant1');
        const liveCopy = msg('assistant1', 'assistant');
        (liveCopy.message.parts![0] as { text: string }).text = 'full streamed text';
        const staleCopy = msg('assistant1', 'assistant');
        (staleCopy.message.parts![0] as { text: string }).text = 'partial';
        const live = thread([msg('user1', 'user'), liveCopy]);
        const snap = thread([msg('user1', 'user'), staleCopy]);

        const { thread: result } = reconcileSnapshot(live, snap, requestedAt);

        expect((result.messages[1].message.parts![0] as { text: string }).text).toBe('full streamed text');
    });

    it('drops messages the server authoritatively excluded (version switch)', () => {
        markLiveWrite('assistant1-v1');
        const requestedAt = Date.now() + 1000; // fetch requested after the old branch streamed
        const live = thread([msg('user1', 'user'), msg('assistant1-v1', 'assistant')]);
        const newBranch = thread([msg('user1', 'user'), msg('assistant1-v2', 'assistant')]);

        const { thread: result, dropped } = reconcileSnapshot(live, newBranch, requestedAt);

        expect(result.messages.map(m => m.id)).toEqual(['user1', 'assistant1-v2']);
        expect(dropped).toEqual(['assistant1-v1']);
        // ...and the vanish guard must NOT resurrect a path-dropped message
        expect(findIllegitimatelyLostMessages(live, result)).toEqual([]);
    });

    it('never resurrects tombstoned messages from a snapshot', () => {
        addTombstone('deleted1');
        const live = thread([msg('user1', 'user')]);
        const snap = thread([msg('user1', 'user'), msg('deleted1', 'assistant')]);

        const { thread: result } = reconcileSnapshot(live, snap, Date.now());

        expect(result.messages.map(m => m.id)).toEqual(['user1']);
    });

    it('keeps an optimistic placeholder whose real counterpart has not broadcast yet, and drops it once superseded', () => {
        const requestedAt = Date.now();
        const optimistic = msg('optimistic-9', 'user', { metadata: { depth: 2, slotId: 'optimistic-9' } });
        const live = thread([msg('user1', 'user'), optimistic]);
        const snap = thread([msg('user1', 'user')]);

        const { thread: kept } = reconcileSnapshot(live, snap, requestedAt);
        expect(kept.messages.map(m => m.id)).toEqual(['user1', 'optimistic-9']);

        // Real counterpart present in snapshot with the same slotId → placeholder superseded.
        const real = msg('user2', 'user', { metadata: { depth: 2, slotId: 'optimistic-9' } });
        const snap2 = thread([msg('user1', 'user'), real]);
        const { thread: superseded } = reconcileSnapshot(live, snap2, requestedAt);
        expect(superseded.messages.map(m => m.id)).toEqual(['user1', 'user2']);
    });
});

describe('findIllegitimatelyLostMessages (vanish guard)', () => {
    it('flags a recently streamed message that disappears without a tombstone', () => {
        markLiveWrite('assistant1');
        const prev = thread([msg('user1', 'user'), msg('assistant1', 'assistant')]);
        const next = thread([msg('user1', 'user')]);

        const lost = findIllegitimatelyLostMessages(prev, next);
        expect(lost.map(m => m.id)).toEqual(['assistant1']);

        const restored = restoreLostMessages(next, lost);
        expect(restored.messages.map(m => m.id)).toEqual(['user1', 'assistant1']);
    });

    it('does not flag legitimate removals (tombstoned, optimistic, slot-replaced, never-live)', () => {
        markLiveWrite('deleted1');
        addTombstone('deleted1');
        markLiveWrite('v1');
        const prev = thread([
            msg('deleted1', 'assistant'),
            msg('optimistic-3', 'user'),
            msg('v1', 'assistant', { metadata: { slotId: 'slot-a' } }),
            msg('history1', 'user'), // never live-written this session
        ]);
        const next = thread([msg('v2', 'assistant', { metadata: { slotId: 'slot-a' } })]);

        expect(findIllegitimatelyLostMessages(prev, next)).toEqual([]);
    });
});

describe('regeneration (pending replacement) exemption', () => {
    it('does not resurrect a message that is being regenerated (removal precedes the replacement broadcast)', () => {
        markLiveWrite('assistant1');
        markPendingReplacement('assistant1');
        const prev = thread([msg('user1', 'user'), msg('assistant1', 'assistant')]);
        const next = thread([msg('user1', 'user')]);
        expect(findIllegitimatelyLostMessages(prev, next)).toEqual([]);

        // Once the retry resolves the guard protects the message again.
        clearPendingReplacement('assistant1');
        expect(findIllegitimatelyLostMessages(prev, next).map(m => m.id)).toEqual(['assistant1']);
    });

    it('does not resurrect the replaced version or the truncated tail after a slot replacement lands', () => {
        markLiveWrite('assistant1');
        markLiveWrite('user2');
        markLiveWrite('assistant2');
        const base = thread([
            msg('user1', 'user'),
            msg('assistant1', 'assistant', { metadata: { slotId: 'slot-1' } }),
            msg('user2', 'user'),
            msg('assistant2', 'assistant'),
        ]);
        // New version arrives for slot-1: replaces assistant1 and truncates the tail.
        const v2 = msg('assistant1-v2', 'assistant', { metadata: { slotId: 'slot-1', versionIndex: 1 } });
        const merged = mergeMessageIntoThread(base, v2);
        expect(merged.messages.map(m => m.id)).toEqual(['user1', 'assistant1-v2']);
        // The guard must treat the whole removal as server-authoritative.
        expect(findIllegitimatelyLostMessages(base, merged)).toEqual([]);
    });
});

describe('mergeMessageIntoThread', () => {
    it('replaces the optimistic placeholder at the same depth instead of duplicating', () => {
        const base = thread([msg('optimistic-1', 'user', { metadata: { depth: 0, slotId: 'optimistic-1' } })]);
        const real = msg('user1', 'user', { metadata: { depth: 0 } });
        const merged = mergeMessageIntoThread(base, real);
        expect(merged.messages.map(m => m.id)).toEqual(['user1']);
        expect(merged.messages[0].metadata?.slotId).toBe('optimistic-1');
    });

    it('never replaces an unrelated stale optimistic user at a different depth', () => {
        // A stale route cache can contain an ancient optimistic user at depth 0.
        // A later real user at depth 2 must append; role-only fallback matching
        // used to replace the old user and produce the reported "new user wipes
        // the first user" half of the P0.
        const stale = thread([
            msg('optimistic-old', 'user', { metadata: { depth: 0, slotId: 'optimistic-old' } }),
            msg('assistant1', 'assistant', { metadata: { depth: 1, slotId: 'assistant1' } }),
        ]);
        const realUser2 = msg('user2', 'user', { metadata: { depth: 2, slotId: 'user2' } });

        const merged = mergeMessageIntoThread(stale, realUser2);

        expect(merged.messages.map(m => m.id)).toEqual(['optimistic-old', 'assistant1', 'user2']);
    });
});
