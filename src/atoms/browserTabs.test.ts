import { describe, expect, it } from 'vitest';
import { makeBlankTab, openUrlInTabs, type WorkspaceBrowserState } from './browserTabs';

describe('openUrlInTabs', () => {
    it('opens the first page in the blank tab the panel starts with', () => {
        const blank = makeBlankTab();
        const state: WorkspaceBrowserState = { tabs: [blank], activeTabId: blank.id };
        const next = openUrlInTabs(state, 'https://example.com', 'user');
        expect(next.tabs).toHaveLength(1);
        expect(next.tabs[0]).toMatchObject({ id: blank.id, url: 'https://example.com', loading: true, origin: 'user' });
        expect(next.activeTabId).toBe(blank.id);
    });

    it('prefers the active blank tab over another blank tab', () => {
        const a = makeBlankTab();
        const b = makeBlankTab();
        const next = openUrlInTabs({ tabs: [a, b], activeTabId: b.id }, 'https://example.com', 'user');
        expect(next.tabs.map(t => t.url)).toEqual(['', 'https://example.com']);
        expect(next.activeTabId).toBe(b.id);
    });

    it('takes a background blank tab when the active one has a page', () => {
        const page = { ...makeBlankTab(), url: 'https://a.test', title: 'A' };
        const blank = makeBlankTab();
        const next = openUrlInTabs({ tabs: [page, blank], activeTabId: page.id }, 'https://b.test', 'agent');
        expect(next.tabs).toHaveLength(2);
        expect(next.tabs[0]).toBe(page);
        expect(next.tabs[1]).toMatchObject({ id: blank.id, url: 'https://b.test', origin: 'agent' });
        expect(next.activeTabId).toBe(blank.id);
    });

    it('appends a tab when every tab has a page, and seeds one when there are none', () => {
        const page = { ...makeBlankTab(), url: 'https://a.test', title: 'A' };
        const next = openUrlInTabs({ tabs: [page], activeTabId: page.id }, 'https://b.test', 'user');
        expect(next.tabs).toHaveLength(2);
        expect(next.tabs[1].url).toBe('https://b.test');
        expect(next.activeTabId).toBe(next.tabs[1].id);

        const seeded = openUrlInTabs(undefined, 'https://c.test', 'user');
        expect(seeded.tabs).toHaveLength(1);
        expect(seeded.tabs[0].url).toBe('https://c.test');
        expect(seeded.activeTabId).toBe(seeded.tabs[0].id);
    });
});
