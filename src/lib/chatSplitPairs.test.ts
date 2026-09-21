import { describe, expect, it } from 'vitest';
import { createChatSplitPairStore, mirrorSplitSide, pairThreads, parseChatSplitPairs, setPairRatio, unpairThread } from './chatSplitPairs';

describe('chatSplitPairs', () => {
    it('pairs both ends, mirrored', () => {
        const pairs = pairThreads({}, 'a', 'b', 'right');
        expect(pairs.a).toEqual({ partnerId: 'b', side: 'right' });
        expect(pairs.b).toEqual({ partnerId: 'a', side: 'left' });
        expect(pairThreads({}, 'a', 'b', 'bottom').b.side).toBe('top');
        expect(mirrorSplitSide('top')).toBe('bottom');
    });

    it('holds one partner per thread: a new pairing evicts the old ones on both sides', () => {
        let pairs = pairThreads({}, 'a', 'b', 'right');
        pairs = pairThreads(pairs, 'c', 'd', 'bottom');
        pairs = pairThreads(pairs, 'a', 'c', 'left');
        expect(Object.keys(pairs).sort()).toEqual(['a', 'c']);
        expect(pairs.a).toEqual({ partnerId: 'c', side: 'left' });
        expect(pairs.c).toEqual({ partnerId: 'a', side: 'right' });
    });

    it('is a no-op for self pairs and identical re-pairs', () => {
        const pairs = pairThreads({}, 'a', 'b', 'right');
        expect(pairThreads(pairs, 'a', 'a', 'right')).toBe(pairs);
        expect(pairThreads(pairs, 'a', 'b', 'right')).toBe(pairs);
        expect(pairThreads(pairs, 'a', 'b', 'bottom')).not.toBe(pairs);
    });

    it('unpairs both ends and ignores strangers', () => {
        const pairs = pairThreads({}, 'a', 'b', 'right');
        expect(unpairThread(pairs, 'b')).toEqual({});
        expect(unpairThread(pairs, 'zzz')).toBe(pairs);
    });

    it('remembers the divider from each side, and keeps it when the pair repeats on a new side', () => {
        let pairs = setPairRatio(pairThreads({}, 'a', 'b', 'right'), 'a', 0.3);
        expect(pairs.a.ratio).toBe(0.3);
        expect(pairs.b.ratio).toBeCloseTo(0.7);
        pairs = pairThreads(pairs, 'a', 'b', 'bottom');
        expect(pairs.a).toEqual({ partnerId: 'b', side: 'bottom', ratio: 0.3 });
        expect(setPairRatio(pairs, 'nobody', 0.5)).toBe(pairs);
    });

    it('parses stored maps defensively', () => {
        expect(parseChatSplitPairs(null)).toEqual({});
        expect(parseChatSplitPairs('{bad')).toEqual({});
        expect(parseChatSplitPairs('[1]')).toEqual({});
        // One-sided or self-referencing entries are dropped.
        expect(parseChatSplitPairs(JSON.stringify({ a: { partnerId: 'b', side: 'right' } }))).toEqual({});
        expect(parseChatSplitPairs(JSON.stringify({ a: { partnerId: 'a', side: 'right' } }))).toEqual({});
        const good = pairThreads({}, 'a', 'b', 'right');
        expect(parseChatSplitPairs(JSON.stringify(good))).toEqual(good);
        expect(parseChatSplitPairs(JSON.stringify({ ...good, c: { partnerId: 'd', side: 'diagonal' } }))).toEqual(good);
    });

    it('persists through the store and notifies subscribers', () => {
        const backing = new Map<string, string>();
        const storage = {
            getItem: (k: string) => backing.get(k) ?? null,
            setItem: (k: string, v: string) => void backing.set(k, v),
            removeItem: (k: string) => void backing.delete(k),
        } as unknown as Storage;
        const store = createChatSplitPairStore(storage);
        let calls = 0;
        const off = store.subscribe(() => calls++);
        store.set(pairThreads(store.get(), 'a', 'b', 'right'));
        expect(calls).toBe(1);
        expect(createChatSplitPairStore(storage).get().a).toEqual({ partnerId: 'b', side: 'right' });
        store.set(store.get());
        expect(calls).toBe(1);
        store.set(unpairThread(store.get(), 'a'));
        expect(backing.size).toBe(0);
        off();
        store.set(pairThreads(store.get(), 'a', 'b', 'right'));
        expect(calls).toBe(2);
    });
});
