// @vitest-environment jsdom
// The pane's screen while an agent streams: only rows that changed are
// drawn again, a redraw never pulls the view into history, and Page Up /
// Page Down page the view or go to the app.
import { act } from 'react';
import { createRoot } from 'react-dom/client';
import { afterEach, describe, expect, it, vi } from 'vitest';

vi.mock('./useTerminalFace', () => ({
    useTerminalFace: () => ({ fontFamily: 'monospace', fontSize: 13, cursorBlink: false }),
}));
vi.mock('@/hooks/useI18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }));

import { ScreenView, TerminalText, useScreenFeed } from './ScreenView';
import type { HerdrPane } from '@/lib/herdr/models';

Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
globalThis.ResizeObserver ??= class {
    observe() {}
    unobserve() {}
    disconnect() {}
} as unknown as typeof ResizeObserver;

let cleanup = async () => {};
afterEach(async () => {
    await cleanup();
    cleanup = async () => {};
});

async function mount(node: React.ReactNode) {
    const host = document.createElement('div');
    document.body.append(host);
    const root = createRoot(host);
    await act(async () => root.render(node));
    cleanup = async () => {
        await act(async () => root.unmount());
        host.remove();
    };
    return { host, render: (n: React.ReactNode) => act(async () => root.render(n)) };
}

const rowsOf = (host: HTMLElement) => Array.from(host.querySelectorAll<HTMLElement>('.whitespace-pre > div'));

describe('TerminalText while a screen streams', () => {
    it('leaves rows that did not change untouched', async () => {
        const { host, render } = await mount(<TerminalText raw={'header\n\x1b[32mstreaming\x1b[0m tex\nfooter'} />);
        const before = rowsOf(host);
        const changed: Node[] = [];
        const mo = new MutationObserver(records => records.forEach(r => changed.push(r.target)));
        mo.observe(host, { subtree: true, childList: true, characterData: true, attributes: true });

        await render(<TerminalText raw={'header\n\x1b[32mstreaming\x1b[0m text\nfooter'} />);
        await Promise.resolve();
        const records = mo.takeRecords();
        records.forEach(r => changed.push(r.target));
        mo.disconnect();

        const after = rowsOf(host);
        expect(after.map(r => r.textContent)).toEqual(['header', 'streaming text', 'footer']);
        expect(after[0]).toBe(before[0]);
        expect(after[2]).toBe(before[2]);
        // Nothing in the first or last row was written.
        for (const target of changed) {
            expect(before[0].contains(target)).toBe(false);
            expect(before[2].contains(target)).toBe(false);
        }
    });

    it('keeps the DOM of rows that scrolled up a line', async () => {
        const { host, render } = await mount(<TerminalText raw={'one\ntwo\nthree\nfour'} />);
        const before = rowsOf(host);
        await render(<TerminalText raw={'two\nthree\nfour\nfive'} />);
        const after = rowsOf(host);
        expect(after.map(r => r.textContent)).toEqual(['two', 'three', 'four', 'five']);
        expect(after.slice(0, 3)).toEqual(before.slice(1));
    });
});

// A painted screen at a fractional scale (Discord: xunflash, KDE Wayland at 125%).
describe('TerminalText on a painted screen', () => {
    it('paints each run the full height of a row a whole number of device pixels tall', async () => {
        const was = window.devicePixelRatio;
        Object.defineProperty(window, 'devicePixelRatio', { configurable: true, value: 1.25 });
        try {
            const { host } = await mount(<TerminalText raw={'\x1b[44m header \x1b[0m plain\n\x1b[41m   \x1b[0m'} fontSize={13} />);
            const text = host.querySelector<HTMLElement>('[data-terminal-text]')!;
            expect(text.style.lineHeight).toBe('16px');
            const rows = rowsOf(host);
            expect(rows.map(r => r.style.height)).toEqual(['16px', '16px']);
            const painted = Array.from(host.querySelectorAll<HTMLElement>('span')).filter(s => s.style.background);
            expect(painted.length).toBe(2);
            for (const s of painted) {
                expect(s.style.display).toBe('inline-block');
                expect(s.style.height).toBe('16px');
                expect(s.style.verticalAlign).toBe('top');
            }
            // Text without a background stays inline, so it selects and copies as text.
            const plain = Array.from(host.querySelectorAll<HTMLElement>('span')).find(s => s.textContent === ' plain')!;
            expect(plain.style.display).toBe('');
        } finally {
            Object.defineProperty(window, 'devicePixelRatio', { configurable: true, value: was });
        }
    });
});

// A screen view over a store whose screen is read by polling (no socket).
function fakeStore(pane: HerdrPane, screen: () => string) {
    const reads: string[] = [];
    const sent: string[] = [];
    const store = {
        backend: {
            socket: () => {
                throw new Error('no socket');
            },
        },
        getState: () => ({ snapshot: { version: null, workspaces: [], tabs: [], panes: [pane] } }),
        rpc: vi.fn(async (method: string, params: { source?: string }) => {
            if (method === 'pane.layout') return { layout: { panes: [{ pane_id: pane.id, rect: { width: 80, height: 24 } }] } };
            if (method === 'pane.read') {
                reads.push(params.source ?? '');
                if (params.source === 'recent') return { read: { text: Array.from({ length: 60 }, (_, i) => `old ${i}`).join('\n') } };
                return { read: { text: screen() } };
            }
            return null;
        }),
        sendText: vi.fn(async (_p: HerdrPane, text: string) => void sent.push(text)),
        sendKeys: vi.fn(async () => {}),
        upload: vi.fn(),
    };
    return { store, reads, sent };
}

const pane = (scrollback: number | null): HerdrPane => ({
    id: 'p1',
    workspaceID: 'w1',
    tabID: 't1',
    cwd: null,
    agent: 'pi',
    title: null,
    agentStatus: 'working',
    sessionAgent: null,
    sessionKind: null,
    sessionID: null,
    scrollback,
});

/** Gives the scroller a layout jsdom doesn't have. */
function layout(el: HTMLElement, box: { height: number; client: number }) {
    let top = 0;
    Object.defineProperty(el, 'scrollHeight', { configurable: true, get: () => box.height });
    Object.defineProperty(el, 'clientHeight', { configurable: true, get: () => box.client });
    Object.defineProperty(el, 'scrollTop', {
        configurable: true,
        get: () => top,
        set: v => (top = Math.max(0, Math.min(v, box.height - box.client))),
    });
}

async function screenView(scrollback: number | null) {
    const p = pane(scrollback);
    const fake = fakeStore(p, () => 'line one\nline two\n$ ');
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    const { host } = await mount(<ScreenView store={fake.store as any} pane={p} />);
    await act(async () => new Promise(r => setTimeout(r, 20)));
    const scroller = host.querySelector<HTMLElement>('.overflow-y-auto')!;
    const input = host.querySelector('textarea')!;
    const key = (k: string, shiftKey = false) =>
        act(async () => {
            input.dispatchEvent(new KeyboardEvent('keydown', { key: k, code: k, shiftKey, bubbles: true }));
            await new Promise(r => setTimeout(r, 10));
        });
    return { ...fake, host, scroller, key };
}

describe('ScreenView scrolling', () => {
    it('does not load history when a redraw clamps the view to the top', async () => {
        const v = await screenView(500);
        const box = { height: 400, client: 300 };
        layout(v.scroller, box);
        v.scroller.scrollTop = 100;
        await act(async () => v.scroller.dispatchEvent(new Event('scroll')));
        // A shorter frame: the content shrinks and the browser clamps the view to 0.
        box.height = 300;
        v.scroller.scrollTop = 0;
        await act(async () => v.scroller.dispatchEvent(new Event('scroll')));
        expect(v.reads).not.toContain('recent');
    });

    it('loads history when the user scrolls to the top', async () => {
        const v = await screenView(500);
        const box = { height: 400, client: 300 };
        layout(v.scroller, box);
        v.scroller.scrollTop = 100;
        await act(async () => v.scroller.dispatchEvent(new Event('scroll')));
        v.scroller.scrollTop = 0;
        await act(async () => v.scroller.dispatchEvent(new Event('scroll')));
        expect(v.reads).toContain('recent');
    });

    it('pages the view on plain Page Up in a pane with history, into history at the top', async () => {
        const v = await screenView(500);
        layout(v.scroller, { height: 300, client: 300 });
        await v.key('PageUp');
        expect(v.reads).toContain('recent');
        expect(v.sent).toEqual([]);
    });

    it('sends plain Page Up to a full-screen app, and pages the view on Shift+Page Up', async () => {
        const v = await screenView(0);
        layout(v.scroller, { height: 300, client: 300 });
        await v.key('PageUp');
        expect(v.sent).toEqual(['\x1b[5~']);
        expect(v.reads).not.toContain('recent');
        await v.key('PageUp', true);
        expect(v.reads).toContain('recent');
        expect(v.sent).toEqual(['\x1b[5~']);
    });

    it('pages down a screenful, and back to the live screen at the end', async () => {
        const v = await screenView(500);
        const box = { height: 1000, client: 300 };
        layout(v.scroller, box);
        v.scroller.scrollTop = 0;
        await act(async () => v.scroller.dispatchEvent(new Event('scroll')));
        await v.key('PageDown');
        expect(v.scroller.scrollTop).toBeGreaterThan(200);
        expect(v.scroller.scrollTop).toBeLessThan(300);
        expect(v.sent).toEqual([]);
    });
});

// A pane herdr sized for its own window, taller than the view (Discord: leslie_luo, oreoft).
describe('ScreenView on a pane taller than the view', () => {
    const ROW = 20;
    const picker = (selected: number) =>
        [
            ' Resume a previous session',
            ...Array.from({ length: 30 }, (_, i) => `${i === selected ? '›' : ' '} session ${i}`),
            ...Array.from({ length: 7 }, () => ''),
            ` ${selected + 1} / 30 · 100%`,
            ' enter resume   esc start new',
        ].join('\n');

    async function tallScreen() {
        let frame = '$ ';
        const p = { ...pane(0), agent: 'codex' };
        const fake = fakeStore(p, () => frame);
        // eslint-disable-next-line @typescript-eslint/no-explicit-any
        const { host } = await mount(<ScreenView store={fake.store as any} pane={p} />);
        await act(async () => new Promise(r => setTimeout(r, 20)));
        const scroller = host.querySelector<HTMLElement>('.overflow-y-auto')!;
        const box = { height: 40 * ROW, client: 10 * ROW };
        layout(scroller, box);
        // Rows laid out ROW px apart, as a browser would.
        const rect = vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
            if (this === scroller) return { top: 0, bottom: box.client } as DOMRect;
            const rows = this.parentElement?.hasAttribute('data-terminal-text') ? Array.from(this.parentElement.children) : null;
            const i = rows ? rows.indexOf(this) : -1;
            const top = i * ROW - scroller.scrollTop;
            return { top, bottom: top + ROW } as DOMRect;
        });
        const input = host.querySelector('textarea')!;
        const press = async (key: string, next: string) => {
            frame = next;
            await act(async () => {
                input.dispatchEvent(new KeyboardEvent('keydown', { key, code: key, bubbles: true }));
                await new Promise(r => setTimeout(r, 120));
            });
        };
        return { scroller, press, restore: () => rect.mockRestore() };
    }

    it('shows a picker that just opened from its top, not only its key hints', async () => {
        const v = await tallScreen();
        await v.press('Enter', picker(0));
        expect(v.scroller.scrollTop).toBe(0);
        v.restore();
    });

    it('follows the selection the arrow keys move', async () => {
        const v = await tallScreen();
        await v.press('Enter', picker(0));
        for (let i = 1; i <= 15; i++) await v.press('ArrowDown', picker(i));
        // Row 16 holds the selection (row 0 is the title).
        const top = v.scroller.scrollTop;
        expect(16 * ROW).toBeGreaterThanOrEqual(top);
        expect(17 * ROW).toBeLessThanOrEqual(top + 10 * ROW);
        v.restore();
    });
});

// The view's grid goes to the host on the screen socket, so the pane is drawn
// at the view's width: a view that never sent it left the pane at herdr-core's
// 200 columns (Discord: tangcuyu, a paired computer's Alma window).
describe('useScreenFeed sizes the pane', () => {
    function fakeSocket() {
        const sock = {
            readyState: 0,
            sent: [] as unknown[],
            onopen: null as ((e: unknown) => void) | null,
            onmessage: null as ((e: { data: string }) => void) | null,
            onclose: null as (() => void) | null,
            onerror: null as (() => void) | null,
            send(data: string) {
                sock.sent.push(JSON.parse(data));
            },
            close() {
                sock.readyState = 3;
            },
            open() {
                sock.readyState = 1;
                sock.onopen?.({});
                sock.onmessage?.({ data: JSON.stringify({ type: 'screen', seq: 1, cols: 200, rows: 120, read: { text: '$ ' } }) });
            },
        };
        return sock;
    }

    it('sends the grid when the socket opens, again when it changes, and on a claim', async () => {
        const sock = fakeSocket();
        const store = {
            backend: { socket: () => sock },
            getState: () => ({ snapshot: { version: null, workspaces: [], tabs: [], panes: [] } }),
            rpc: vi.fn(async () => null),
        };
        let claim = () => {};
        function Probe({ size }: { size: { cols: number; rows: number } | null }) {
            // eslint-disable-next-line @typescript-eslint/no-explicit-any
            const feed = useScreenFeed(store as any, 'p1', size);
            claim = feed.claimSize;
            return null;
        }
        const settle = () => act(async () => new Promise(r => setTimeout(r, 100)));
        const { render } = await mount(<Probe size={{ cols: 90, rows: 30 }} />);
        await settle();
        await act(async () => sock.open());
        expect(sock.sent).toEqual([{ type: 'size', cols: 90, rows: 30 }]);

        await render(<Probe size={{ cols: 120, rows: 40 }} />);
        await settle();
        expect(sock.sent.at(-1)).toEqual({ type: 'size', cols: 120, rows: 40 });

        // The same size again goes only when the view claims it.
        await render(<Probe size={{ cols: 120, rows: 40 }} />);
        await settle();
        expect(sock.sent).toHaveLength(2);
        await act(async () => claim());
        await settle();
        expect(sock.sent).toHaveLength(3);
    });
});
