import { describe, expect, it } from 'vitest';
import type { MentionTab } from '@/atoms/references';
import { MENTION_PINS_STORAGE_KEY, readPinnedMentionTabs, samePins, writePinnedMentionTabs } from './mentionPins';

function memoryStorage(): Storage {
    const m = new Map<string, string>();
    return {
        get length() {
            return m.size;
        },
        clear: () => m.clear(),
        getItem: k => m.get(k) ?? null,
        key: i => [...m.keys()][i] ?? null,
        removeItem: k => void m.delete(k),
        setItem: (k, v) => void m.set(k, v),
    };
}

const tab = (uri: string, pinned: boolean, attached = false): MentionTab => ({ token: { uri, label: uri.slice(7), kind: 'thread' }, pinned, attached });

describe('mention pins', () => {
    it('round-trips only the pinned tabs, detached, in pin order', () => {
        const storage = memoryStorage();
        writePinnedMentionTabs(storage, [tab('alma://thread/a', true, true), tab('alma://thread/b', false, true), tab('alma://thread/c', true)]);
        const restored = readPinnedMentionTabs(storage);
        expect(restored.map(t => t.token.uri)).toEqual(['alma://thread/a', 'alma://thread/c']);
        expect(restored.every(t => t.pinned && !t.attached)).toBe(true);
    });

    it('clears the record when the last pin goes, and survives garbage', () => {
        const storage = memoryStorage();
        writePinnedMentionTabs(storage, [tab('alma://thread/a', true)]);
        writePinnedMentionTabs(storage, [tab('alma://thread/a', false)]);
        expect(storage.getItem(MENTION_PINS_STORAGE_KEY)).toBeNull();
        storage.setItem(MENTION_PINS_STORAGE_KEY, '{not json');
        expect(readPinnedMentionTabs(storage)).toEqual([]);
        storage.setItem(MENTION_PINS_STORAGE_KEY, JSON.stringify([{ uri: '' }, { uri: 'alma://thread/x', label: 'x', kind: 'thread' }, 7]));
        expect(readPinnedMentionTabs(storage).map(t => t.token.uri)).toEqual(['alma://thread/x']);
    });

    it('treats a strip edit that leaves the pins alone as no change', () => {
        const before = [tab('alma://thread/a', true), tab('alma://thread/b', false, true)];
        expect(samePins(before, [tab('alma://thread/a', true), tab('alma://thread/c', false, true)])).toBe(true);
        expect(samePins(before, [tab('alma://thread/a', true), tab('alma://thread/b', true)])).toBe(false);
        expect(samePins(before, [tab('alma://thread/a', false)])).toBe(false);
    });
});
