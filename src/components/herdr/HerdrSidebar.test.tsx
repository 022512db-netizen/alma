// @vitest-environment jsdom
// With the space chips scrolled out of sight, the header names the space in
// view and switches it from a menu.
import { act } from 'react';
import { createRoot } from 'react-dom/client';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { AgentsState } from '@/lib/herdr/agentsStore';
import type { HerdrPane } from '@/lib/herdr/models';

vi.mock('@/hooks/useI18n', () => ({ useI18n: () => ({ t: (key: string) => key, getCurrentLanguage: () => 'en' }) }));
vi.mock('@/hooks', () => ({ useSettings: () => ({ settings: null }) }));
vi.mock('@/contexts/usePlatformContext', () => ({ usePlatformContext: () => ({ isMac: true }) }));
vi.mock('./SidebarSideToggle', () => ({ SidebarSideToggle: () => null }));
vi.mock('./HerdrDialogs', () => ({
    AddComputerDialog: () => null,
    CloseConfirm: () => null,
    ManageComputersDialog: () => null,
    NewWorkspaceDialog: () => null,
    RenameDialog: () => null,
}));
vi.mock('./HostRouteLine', () => ({ HostRouteLine: () => null, useHostName: () => () => 'hq', useRouteLook: () => () => null }));

const pane = (id: string, ws: string): HerdrPane =>
    ({ id, workspaceID: ws, tabID: `t-${id}`, cwd: null, agent: 'claude', title: id, agentStatus: 'idle' }) as HerdrPane;
const state: AgentsState = {
    available: true,
    herdrOnline: true,
    offlineReason: null,
    connected: true,
    live: true,
    muted: null,
    mutedTabs: null,
    restarts: {},
    snapshot: {
        version: '1',
        workspaces: [
            { id: 'w1', label: 'magpie', tabCount: 1 },
            { id: 'w2', label: 'alma', tabCount: 1 },
        ],
        tabs: [
            { id: 't-a', workspaceID: 'w1', number: 1, label: 'a', agentStatus: 'idle' },
            { id: 't-b', workspaceID: 'w2', number: 1, label: 'b', agentStatus: 'idle' },
        ],
        panes: [pane('a', 'w1'), pane('b', 'w2')],
    },
};
const host = { id: 'h1', remote: false };
vi.mock('@/lib/herdr/hooks', () => ({
    agentsRoute: () => null,
    paneRoute: () => '/agents',
    useAgents: () => state,
    useHerdrHosts: () => ({ hosts: [host], selected: 'h1', canRemember: false, ready: true }),
    useNow: () => Date.now(),
    useSelectedHost: () => ({ host, store: {} }),
}));
vi.mock('@/lib/herdr/activity', async orig => ({ ...(await orig<object>()), useActivity: () => null }));

import { HerdrSidebar } from './HerdrSidebar';

Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
globalThis.ResizeObserver ??= class {
    observe() {}
    unobserve() {}
    disconnect() {}
} as unknown as typeof ResizeObserver;
let seen: ((visible: boolean) => void) | null = null;
globalThis.IntersectionObserver = class {
    constructor(private cb: IntersectionObserverCallback) {}
    observe(el: Element) {
        seen = v => this.cb([{ isIntersecting: v, target: el } as IntersectionObserverEntry], this as unknown as IntersectionObserver);
    }
    disconnect() {
        seen = null;
    }
} as unknown as typeof IntersectionObserver;
Element.prototype.scrollTo ??= function () {};

let cleanup = async () => {};
afterEach(async () => {
    await cleanup();
    cleanup = async () => {};
    localStorage.clear();
});

describe('HerdrSidebar space switcher', () => {
    it('appears once the chips scroll away and switches the space', async () => {
        const el = document.createElement('div');
        document.body.append(el);
        const root = createRoot(el);
        await act(async () =>
            root.render(
                <MemoryRouter>
                    <HerdrSidebar />
                </MemoryRouter>
            )
        );
        cleanup = async () => {
            await act(async () => root.unmount());
            el.remove();
        };
        const header = () => el.querySelector('.mx-\\[8px\\].mt-\\[14px\\]')!;
        expect(seen).toBeTruthy();
        expect(header().textContent).not.toContain('herdr.sidebar.all');

        await act(async () => seen!(false));
        expect(header().textContent).toContain('herdr.sidebar.all');

        const trigger = [...header().querySelectorAll('button')].find(b => b.textContent?.includes('herdr.sidebar.all'))!;
        await act(async () => trigger.dispatchEvent(new MouseEvent('click', { bubbles: true })));
        const item = [...document.querySelectorAll('[role="menuitemradio"]')].find(b => b.textContent === 'alma') as HTMLElement;
        expect(item).toBeTruthy();
        await act(async () => item.click());

        expect(localStorage.getItem('alma.herdr.project.h1')).toBe('w2');
        expect(header().textContent).toContain('alma');
        expect(el.querySelector('nav')!.textContent).not.toContain('a​');

        await act(async () => seen!(true));
        // Back in sight, the chips name the space again; the header lets go once its fade is done.
        await vi.waitFor(() => expect(header().textContent).not.toContain('alma'));
    });
});
