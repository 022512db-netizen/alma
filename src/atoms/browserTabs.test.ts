import { describe, expect, it } from 'vitest';
import {
    claimTabForUser,
    closeEnvironmentTabs,
    isUserOwnedTab,
    makeBlankTab,
    MAX_BACKGROUND_AGENT_BROWSERS,
    openPopupFromTab,
    openTabInEnvironment,
    openUrlForAgent,
    openUrlForBackgroundAgent,
    openUrlInTabs,
    withAgentBrowsingWorkspace,
    type WorkspaceBrowserState,
} from './browserTabs';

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

describe('openPopupFromTab', () => {
    it('opens the popup as a foreground tab right after the opener, inheriting its owner', () => {
        const a = { ...makeBlankTab(), url: 'https://a.test', origin: 'agent' as const };
        const b = { ...makeBlankTab(), url: 'https://b.test', origin: 'user' as const };
        const next = openPopupFromTab({ tabs: [a, b], activeTabId: b.id }, a.id, 'https://popup.test');
        expect(next.tabs.map(t => t.url)).toEqual(['https://a.test', 'https://popup.test', 'https://b.test']);
        expect(next.tabs[1]).toMatchObject({ url: 'https://popup.test', loading: true, origin: 'agent' });
        expect(next.activeTabId).toBe(next.tabs[1].id);
        expect(next.tabs[0]).toBe(a);
        expect(next.tabs[2]).toBe(b);
    });

    it('keeps the opener in front for a Cmd/Ctrl+click (background-tab), like a browser', () => {
        const a = { ...makeBlankTab(), url: 'https://a.test', origin: 'user' as const };
        const b = { ...makeBlankTab(), url: 'https://b.test' };
        const next = openPopupFromTab({ tabs: [a, b], activeTabId: a.id }, a.id, 'https://a.test/next', { background: true });
        expect(next.tabs.map(t => t.url)).toEqual(['https://a.test', 'https://a.test/next', 'https://b.test']);
        expect(next.activeTabId).toBe(a.id);
        expect(next.tabs[1]).toMatchObject({ url: 'https://a.test/next', loading: true, origin: 'user' });
    });

    it('still comes to the front when asked to stay behind but nothing is in front', () => {
        const next = openPopupFromTab({ tabs: [], activeTabId: '' }, undefined, 'https://popup.test', { background: true });
        expect(next.activeTabId).toBe(next.tabs[0].id);
    });

    it('appends at the end when the opener is unknown', () => {
        const a = { ...makeBlankTab(), url: 'https://a.test' };
        const next = openPopupFromTab({ tabs: [a], activeTabId: a.id }, undefined, 'https://popup.test');
        expect(next.tabs.map(t => t.url)).toEqual(['https://a.test', 'https://popup.test']);
        expect(next.activeTabId).toBe(next.tabs[1].id);
        expect(next.tabs[1].origin).toBeUndefined();
    });
});

describe('tab ownership', () => {
    it('treats any page the agent did not open, and any pinned page, as the user’s', () => {
        expect(isUserOwnedTab(undefined)).toBe(false);
        expect(isUserOwnedTab(makeBlankTab())).toBe(false);
        expect(isUserOwnedTab({ ...makeBlankTab(), url: 'https://a.test' })).toBe(true);
        expect(isUserOwnedTab({ ...makeBlankTab(), url: 'https://a.test', origin: 'agent' })).toBe(false);
        // Been: the agent opened it once, he pinned it and kept reading it —
        // that pin makes it his, however the tab was born.
        expect(isUserOwnedTab({ ...makeBlankTab(), url: 'https://a.test', origin: 'agent', pinned: true })).toBe(true);
    });

    it('claiming a tab flips it to the user and releases it as the agent’s working tab', () => {
        const agent = { ...makeBlankTab(), url: 'https://a.test', origin: 'agent' as const };
        const next = claimTabForUser({ tabs: [agent], activeTabId: agent.id, agentTabId: agent.id }, agent.id, { url: 'https://b.test' });
        expect(next.tabs[0]).toMatchObject({ id: agent.id, url: 'https://b.test', origin: 'user' });
        expect(next.agentTabId).toBeUndefined();
    });

    it('leaves a pinned agent-born tab alone when the user is reading it', () => {
        const pinned = { ...makeBlankTab(), url: 'https://a.test', origin: 'agent' as const, pinned: true };
        const { state, background } = openUrlForAgent({ tabs: [pinned], activeTabId: pinned.id }, 'https://search.test', { userReading: true });
        expect(background).toBe(true);
        expect(state.tabs[0]).toBe(pinned);
        expect(state.activeTabId).toBe(pinned.id);
        expect(state.tabs[1]).toMatchObject({ url: 'https://search.test', origin: 'agent' });
        expect(state.agentTabId).toBe(state.tabs[1].id);
    });
});

describe('openUrlForBackgroundAgent', () => {
    it('gives a workspace with no browser yet an agent tab in front', () => {
        const state = openUrlForBackgroundAgent(undefined, 'https://example.com');
        expect(state.tabs).toHaveLength(1);
        expect(state.tabs[0]).toMatchObject({ url: 'https://example.com', origin: 'agent' });
        expect(state.agentTabId).toBe(state.tabs[0].id);
        expect(state.activeTabId).toBe(state.tabs[0].id);
    });

    it("replaces the agent's previous tab instead of piling up, and leaves the user's pages alone", () => {
        const mine = { ...makeBlankTab(), url: 'https://mine.test', origin: 'user' as const };
        const agent = { ...makeBlankTab(), url: 'https://old.test', origin: 'agent' as const };
        const state = openUrlForBackgroundAgent({ tabs: [mine, agent], activeTabId: agent.id, agentTabId: agent.id }, 'https://new.test');
        expect(state.tabs.map(t => t.url)).toEqual(['https://mine.test', 'https://new.test']);
        expect(state.agentTabId).toBe(state.tabs[1].id);
        expect(state.activeTabId).toBe(state.tabs[1].id);
    });

    it('keeps a pinned tab the agent once opened', () => {
        const pinned = { ...makeBlankTab(), url: 'https://kept.test', origin: 'agent' as const, pinned: true };
        const state = openUrlForBackgroundAgent({ tabs: [pinned], activeTabId: pinned.id, agentTabId: pinned.id }, 'https://new.test');
        expect(state.tabs.map(t => t.url)).toEqual(['https://kept.test', 'https://new.test']);
    });
});

describe('withAgentBrowsingWorkspace', () => {
    it('moves a workspace to the most-recent end and caps the list', () => {
        let list: string[] = [];
        for (let i = 0; i < MAX_BACKGROUND_AGENT_BROWSERS + 2; i++) list = withAgentBrowsingWorkspace(list, `ws${i}`);
        expect(list).toHaveLength(MAX_BACKGROUND_AGENT_BROWSERS);
        expect(withAgentBrowsingWorkspace(['a', 'b'], 'a')).toEqual(['b', 'a']);
    });
});

describe('browser environments', () => {
    const page = (url: string, envId?: string) => ({ ...makeBlankTab(envId), url, title: url });

    it('opens a page in another environment as a new tab beside it, and just switches a blank tab', () => {
        const a = page('https://a.test/');
        const b = page('https://b.test/');
        const next = openTabInEnvironment({ tabs: [a, b], activeTabId: b.id }, a.id, 'work');
        expect(next.tabs.map(t => [t.url, t.envId])).toEqual([
            ['https://a.test/', undefined],
            ['https://a.test/', 'work'],
            ['https://b.test/', undefined],
        ]);
        expect(next.activeTabId).toBe(next.tabs[1].id);

        const blank = makeBlankTab();
        const switched = openTabInEnvironment({ tabs: [blank], activeTabId: blank.id }, blank.id, 'work');
        expect(switched.tabs).toHaveLength(1);
        expect(switched.tabs[0]).toMatchObject({ id: blank.id, envId: 'work' });
        // Back to the default environment clears the field.
        expect(openTabInEnvironment(switched, blank.id, 'default').tabs[0].envId).toBeUndefined();
    });

    it('closing an environment keeps the other tabs, fixes the active and agent tab, and never leaves the strip empty', () => {
        const a = page('https://a.test/');
        const w = page('https://w.test/', 'work');
        const state: WorkspaceBrowserState = { tabs: [a, w], activeTabId: w.id, agentTabId: w.id };
        const next = closeEnvironmentTabs(state, 'work');
        expect(next.tabs.map(t => t.id)).toEqual([a.id]);
        expect(next.activeTabId).toBe(a.id);
        expect(next.agentTabId).toBeUndefined();

        const only = closeEnvironmentTabs({ tabs: [w], activeTabId: w.id }, 'work');
        expect(only.tabs).toHaveLength(1);
        expect(only.tabs[0].url).toBe('');
        expect(only.tabs[0].envId).toBeUndefined();
        expect(only.activeTabId).toBe(only.tabs[0].id);
        // Nothing in that environment: the same object back.
        expect(closeEnvironmentTabs(state, 'other')).toBe(state);
    });

    it('the agent opens its page in the environment it asked for, and a popup inherits the opener’s', () => {
        const { state } = openUrlForAgent(undefined, 'https://x.test/', { userReading: false, envId: 'work' });
        expect(state.tabs[0]).toMatchObject({ url: 'https://x.test/', envId: 'work', origin: 'agent' });
        const popup = openPopupFromTab(state, state.tabs[0].id, 'https://login.test/');
        expect(popup.tabs[1]).toMatchObject({ url: 'https://login.test/', envId: 'work' });
        expect(openUrlForBackgroundAgent(undefined, 'https://y.test/', 'work').tabs[0].envId).toBe('work');
    });
});
