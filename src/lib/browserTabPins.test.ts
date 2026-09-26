import { describe, expect, it } from 'vitest';
import type { BrowserTab } from '@/atoms/browserTabs';
import { dropPinsInEnvironment, readPinnedBrowserTabs, setTabPinned, withPinnedTabs, writePinnedBrowserTabs } from './browserTabPins';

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

let seq = 0;
const makeId = () => `t${++seq}`;
const tab = (url: string, extra: Partial<BrowserTab> = {}): BrowserTab => ({
    id: makeId(),
    url,
    title: url ? new URL(url).hostname : '',
    canGoBack: false,
    canGoForward: false,
    loading: false,
    ...extra,
});
const blank = () => tab('');

describe('browser tab pins', () => {
    it('remembers the pinned subset per workspace and clears it when nothing is pinned', () => {
        const storage = memoryStorage();
        writePinnedBrowserTabs(storage, 'ws1', [tab('https://a.test/', { pinned: true }), tab('https://b.test/'), tab('https://c.test/', { pinned: true })]);
        writePinnedBrowserTabs(storage, 'ws2', [tab('https://d.test/', { pinned: true })]);
        expect(readPinnedBrowserTabs(storage, 'ws1').map(p => p.url)).toEqual(['https://a.test/', 'https://c.test/']);
        expect(readPinnedBrowserTabs(storage, 'ws2').map(p => p.url)).toEqual(['https://d.test/']);
        writePinnedBrowserTabs(storage, 'ws1', [tab('https://a.test/')]);
        expect(readPinnedBrowserTabs(storage, 'ws1')).toEqual([]);
        expect(readPinnedBrowserTabs(storage, 'ws2')).toHaveLength(1);
    });

    it('seeds an empty strip with the pins in front of the blank tab, showing the first pin', () => {
        const state = withPinnedTabs(undefined, [{ url: 'https://a.test/', title: 'A' }], makeId, blank);
        expect(state.tabs.map(t => [t.url, !!t.pinned])).toEqual([
            ['https://a.test/', true],
            ['', false],
        ]);
        expect(state.activeTabId).toBe(state.tabs[0].id);
    });

    it('adds only the pins a live strip is missing and keeps the same object when it has them all', () => {
        const a = tab('https://a.test/', { pinned: true });
        const b = tab('https://b.test/');
        const cur = { tabs: [a, b], activeTabId: b.id };
        expect(withPinnedTabs(cur, [{ url: 'https://a.test/', title: 'A' }], makeId, blank)).toBe(cur);
        const next = withPinnedTabs(
            cur,
            [
                { url: 'https://a.test/', title: 'A' },
                { url: 'https://c.test/', title: 'C' },
            ],
            makeId,
            blank
        );
        expect(next.tabs.map(t => t.url)).toEqual(['https://a.test/', 'https://c.test/', 'https://b.test/']);
        expect(next.activeTabId).toBe(b.id);
    });

    it('pinning moves a tab to the seam between the groups, unpinning leaves it there', () => {
        const a = tab('https://a.test/', { pinned: true });
        const b = tab('https://b.test/');
        const c = tab('https://c.test/');
        const pinnedC = setTabPinned({ tabs: [a, b, c], activeTabId: c.id }, c.id, true);
        expect(pinnedC.tabs.map(t => t.url)).toEqual(['https://a.test/', 'https://c.test/', 'https://b.test/']);
        expect(pinnedC.tabs[1].pinned).toBe(true);
        const unpinnedA = setTabPinned(pinnedC, a.id, false);
        expect(unpinnedA.tabs.map(t => t.url)).toEqual(['https://c.test/', 'https://a.test/', 'https://b.test/']);
        expect(unpinnedA.tabs[1].pinned).toBeUndefined();
        expect(setTabPinned(unpinnedA, a.id, false)).toBe(unpinnedA);
    });

    it('pinning the agent’s tab makes it the user’s and releases it as the agent’s working tab', () => {
        const agent = { ...tab('https://a.test/'), origin: 'agent' as const };
        const next = setTabPinned({ tabs: [agent], activeTabId: agent.id, agentTabId: agent.id }, agent.id, true);
        expect(next.tabs[0]).toMatchObject({ pinned: true, origin: 'user' });
        expect(next.agentTabId).toBeUndefined();
    });
});

describe('browser tab pins across environments', () => {
    it('keeps the same site pinned once per environment and restores each in its own environment', () => {
        const storage = memoryStorage();
        writePinnedBrowserTabs(storage, 'ws1', [tab('https://a.test/', { pinned: true }), tab('https://a.test/', { pinned: true, envId: 'work' })]);
        const pins = readPinnedBrowserTabs(storage, 'ws1');
        expect(pins.map(p => [p.url, p.envId])).toEqual([
            ['https://a.test/', undefined],
            ['https://a.test/', 'work'],
        ]);
        const state = withPinnedTabs(undefined, pins, makeId, blank);
        expect(state.tabs.filter(t => t.pinned).map(t => t.envId)).toEqual([undefined, 'work']);
        // A strip that already has the default one only gains the work one.
        const a = tab('https://a.test/', { pinned: true });
        const next = withPinnedTabs({ tabs: [a], activeTabId: a.id }, pins, makeId, blank);
        expect(next.tabs.map(t => t.envId)).toEqual([undefined, 'work']);
    });

    it('drops a deleted environment’s pins from every workspace', () => {
        const storage = memoryStorage();
        writePinnedBrowserTabs(storage, 'ws1', [tab('https://a.test/', { pinned: true }), tab('https://b.test/', { pinned: true, envId: 'work' })]);
        writePinnedBrowserTabs(storage, 'ws2', [tab('https://c.test/', { pinned: true, envId: 'work' })]);
        dropPinsInEnvironment(storage, 'work');
        expect(readPinnedBrowserTabs(storage, 'ws1').map(p => p.url)).toEqual(['https://a.test/']);
        expect(readPinnedBrowserTabs(storage, 'ws2')).toEqual([]);
    });
});
