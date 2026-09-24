import { describe, expect, it } from 'vitest';
import { capSessions, createDockSessionStore, restoreBrowserTabs, snapshotBrowserTabs, type DockSession } from './dockSession';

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

const base: Omit<DockSession, 'savedAt'> = {
    workspaceId: 'ws1',
    activeTab: 'preview',
    selectedFilePath: 'src/a.ts',
    browserTabs: [{ url: 'https://a.test/', title: 'A' }],
    activeBrowserTab: 0,
};

describe('dock session store', () => {
    it('restores a thread once per process, and a saved thread never in the same process', () => {
        const storage = memoryStorage();
        const previousLaunch = createDockSessionStore(storage);
        previousLaunch.save('t1', base);

        const thisLaunch = createDockSessionStore(storage);
        const first = thisLaunch.takeForResume('t1');
        expect(first?.selectedFilePath).toBe('src/a.ts');
        expect(thisLaunch.takeForResume('t1')).toBeNull();

        thisLaunch.save('t2', base);
        expect(thisLaunch.takeForResume('t2')).toBeNull();
        expect(thisLaunch.isTouched('t2')).toBe(true);
    });

    it('closing the dock drops the record so it does not spring back after relaunch', () => {
        const storage = memoryStorage();
        createDockSessionStore(storage).save('t1', base);
        createDockSessionStore(storage).remove('t1');
        expect(createDockSessionStore(storage).takeForResume('t1')).toBeNull();
    });

    it('survives garbage in storage', () => {
        const storage = memoryStorage();
        storage.setItem('alma:artifact-dock-sessions', '[not json');
        const store = createDockSessionStore(storage);
        expect(store.takeForResume('t1')).toBeNull();
        store.save('t1', base);
        expect(createDockSessionStore(storage).takeForResume('t1')?.workspaceId).toBe('ws1');
    });

    it('evicts the oldest records past the cap', () => {
        const store: Record<string, DockSession> = {};
        for (let i = 0; i < 5; i++) store[`t${i}`] = { ...base, savedAt: i };
        expect(Object.keys(capSessions(store, 3)).sort()).toEqual(['t2', 't3', 't4']);
    });
});

describe('browser tab snapshot / restore', () => {
    it('keeps only tabs with a page and remembers which was active', () => {
        const snap = snapshotBrowserTabs({
            tabs: [
                { id: 'a', url: '', title: '', canGoBack: false, canGoForward: false, loading: false },
                { id: 'b', url: 'https://b.test/', title: 'B', canGoBack: true, canGoForward: false, loading: false, origin: 'agent' },
                { id: 'c', url: 'https://c.test/', title: 'C', canGoBack: false, canGoForward: false, loading: false },
            ],
            activeTabId: 'c',
        });
        expect(snap.browserTabs.map(t => t.url)).toEqual(['https://b.test/', 'https://c.test/']);
        expect(snap.browserTabs[0].origin).toBe('agent');
        expect(snap.activeBrowserTab).toBe(1);

        let n = 0;
        const restored = restoreBrowserTabs(snap, () => `id${++n}`);
        expect(restored?.tabs.map(t => t.url)).toEqual(['https://b.test/', 'https://c.test/']);
        expect(restored?.activeTabId).toBe('id2');
        expect(restored?.tabs.every(t => t.loading)).toBe(true);
        // The agent's page is still the agent's tab after a restore.
        expect(restored?.agentTabId).toBe('id1');
    });

    it('restores no agent tab when the agent had none (or only pinned ones)', () => {
        const snap = snapshotBrowserTabs({
            tabs: [
                { id: 'a', url: 'https://a.test/', title: 'A', canGoBack: false, canGoForward: false, loading: false, origin: 'agent', pinned: true },
                { id: 'b', url: 'https://b.test/', title: 'B', canGoBack: false, canGoForward: false, loading: false, origin: 'user' },
            ],
            activeTabId: 'b',
        });
        expect(restoreBrowserTabs(snap, () => 'x')?.agentTabId).toBeUndefined();
    });

    it('a blank active tab means no active page; nothing saved restores nothing', () => {
        const snap = snapshotBrowserTabs({
            tabs: [{ id: 'a', url: '', title: '', canGoBack: false, canGoForward: false, loading: false }],
            activeTabId: 'a',
        });
        expect(snap.activeBrowserTab).toBe(-1);
        expect(restoreBrowserTabs(snap, () => 'x')).toBeUndefined();
    });
});
