import { readFileSync } from 'node:fs';
import path from 'node:path';
import vm from 'node:vm';
import { describe, expect, it } from 'vitest';

const BACKGROUND_JS_PATH = path.resolve(process.cwd(), 'electron/chrome-extension/background.js');
const BACKGROUND_SOURCE = readFileSync(BACKGROUND_JS_PATH, 'utf8');

type Listener<T extends unknown[]> = (...args: T) => void;

interface MockWsInstance {
    url: string;
    readyState: number;
    sent: unknown[];
    closedWith: { code?: number; reason?: string } | null;
    onopen: (() => void) | null;
    onmessage: ((ev: { data: string }) => void) | null;
    onclose: ((ev: { code: number; reason: string }) => void) | null;
    onerror: ((err: unknown) => void) | null;
    open(): void;
    receive(payload: unknown): void;
    triggerClose(code?: number, reason?: string): void;
    send(raw: string): void;
    close(code?: number, reason?: string): void;
}

function createHarness(
    opts: {
        delayConfig?: Promise<void>;
        removeTabImpl?: (tabId: number) => Promise<void>;
        detachImpl?: (target: { tabId: number }) => Promise<void>;
    } = {}
) {
    let now = 1_000_000;
    const sockets: MockWsInstance[] = [];
    const alarmListeners: Listener<[{ name: string }]>[] = [];
    const tabRemovedListeners: Listener<[number]>[] = [];
    const debuggerDetachListeners: Listener<[{ tabId?: number }, string]>[] = [];
    const runtimeMessageListeners: Listener<[Record<string, unknown>, unknown, (resp: unknown) => void]>[] = [];

    class MockWebSocket implements MockWsInstance {
        static readonly CONNECTING = 0;
        static readonly OPEN = 1;
        static readonly CLOSING = 2;
        static readonly CLOSED = 3;

        url: string;
        readyState = MockWebSocket.CONNECTING;
        sent: unknown[] = [];
        closedWith: { code?: number; reason?: string } | null = null;
        onopen: (() => void) | null = null;
        onmessage: ((ev: { data: string }) => void) | null = null;
        onclose: ((ev: { code: number; reason: string }) => void) | null = null;
        onerror: ((err: unknown) => void) | null = null;

        constructor(url: string) {
            this.url = url;
            sockets.push(this);
        }

        open() {
            this.readyState = MockWebSocket.OPEN;
            this.onopen?.();
        }

        receive(payload: unknown) {
            this.onmessage?.({ data: typeof payload === 'string' ? payload : JSON.stringify(payload) });
        }

        triggerClose(code = 1006, reason = '') {
            this.readyState = MockWebSocket.CLOSED;
            this.onclose?.({ code, reason });
        }

        send(raw: string) {
            this.sent.push(JSON.parse(raw));
        }

        close(code?: number, reason?: string) {
            this.closedWith = { code, reason };
            this.readyState = MockWebSocket.CLOSED;
        }
    }

    const chrome = {
        storage: {
            local: {
                get: async () => {
                    if (opts.delayConfig) await opts.delayConfig;
                    return { relayPort: 23001, authToken: 'tok-test' };
                },
                set: async () => {},
            },
            onChanged: {
                addListener: () => {},
            },
        },
        action: {
            setBadgeText: () => {},
            setBadgeBackgroundColor: () => {},
        },
        alarms: {
            create: () => {},
            onAlarm: {
                addListener: (fn: Listener<[{ name: string }]>) => alarmListeners.push(fn),
            },
        },
        tabs: {
            onRemoved: {
                addListener: (fn: Listener<[number]>) => tabRemovedListeners.push(fn),
            },
            query: async () => [],
            create: async () => ({ id: 1, url: 'about:blank', title: '', windowId: 1 }),
            update: async (id: number, { url }: { url: string }) => ({ id, url, title: '' }),
            remove: async (tabId: number) => {
                if (opts.removeTabImpl) {
                    await opts.removeTabImpl(tabId);
                }
                for (const fn of tabRemovedListeners) fn(tabId);
            },
            get: async (id: number) => ({ id, url: 'https://example.com', title: 'Example' }),
        },
        debugger: {
            attach: async () => {},
            detach: async (target: { tabId: number }) => {
                if (opts.detachImpl) {
                    await opts.detachImpl(target);
                } else {
                    for (const fn of debuggerDetachListeners) fn({ tabId: target.tabId }, 'canceled_by_user');
                }
            },
            sendCommand: async () => ({}),
            onEvent: { addListener: () => {} },
            onDetach: {
                addListener: (fn: Listener<[{ tabId?: number }, string]>) => debuggerDetachListeners.push(fn),
            },
        },
        runtime: {
            onMessage: {
                addListener: (fn: Listener<[Record<string, unknown>, unknown, (resp: unknown) => void]>) => runtimeMessageListeners.push(fn),
            },
        },
    };

    const FakeDate = class extends Date {
        static override now() {
            return now;
        }
    };

    const timers: ReturnType<typeof setInterval>[] = [];
    const ctx = vm.createContext({
        chrome,
        WebSocket: MockWebSocket,
        Date: FakeDate,
        fetch: async () => ({ ok: false }),
        console: { log: () => {}, warn: () => {}, error: () => {} },
        setTimeout: (fn: () => void, ms: number) => {
            const t = setTimeout(fn, ms);
            t.unref?.();
            return t;
        },
        clearTimeout,
        setInterval: (fn: () => void, ms: number) => {
            const t = setInterval(fn, ms);
            t.unref?.();
            timers.push(t);
            return t;
        },
        clearInterval,
    });

    vm.runInContext(BACKGROUND_SOURCE, ctx, { filename: 'background.js' });

    const flush = async () => {
        for (let i = 0; i < 6; i++) {
            await new Promise(r => setImmediate(r));
        }
    };

    const cleanup = () => {
        for (const t of timers) clearInterval(t);
    };

    return {
        sockets,
        alarmListeners,
        tabRemovedListeners,
        debuggerDetachListeners,
        runtimeMessageListeners,
        advanceTime: (ms: number) => {
            now += ms;
        },
        flush,
        cleanup,
    };
}

describe('chrome-extension/background.js', () => {
    it('registers MV3 alarm, tab, and debugger listeners synchronously before async init finishes', async () => {
        let resolveConfig!: () => void;
        const delayConfig = new Promise<void>(r => {
            resolveConfig = r;
        });
        const h = createHarness({ delayConfig });
        try {
            expect(h.alarmListeners.length).toBe(1);
            expect(h.tabRemovedListeners.length).toBe(1);
            expect(h.debuggerDetachListeners.length).toBe(1);
            expect(h.sockets.length).toBe(0);

            // An alarm firing while loadConfig() is still pending must NOT connect with an empty token.
            h.alarmListeners[0]({ name: 'alma-keepalive' });
            await h.flush();
            expect(h.sockets.length).toBe(0);

            resolveConfig();
            await h.flush();
            expect(h.sockets.length).toBe(1);
            expect(h.sockets[0].url).toContain('token=tok-test');
        } finally {
            h.cleanup();
        }
    });

    it('unconditionally broadcasts clean attachedTabs status after handleTabsClose (Issue 2)', async () => {
        // Simulate Chrome firing debugger.onDetach before attachedTabs is cleared
        // (or silently swallowing detach), and tabs.onRemoved running after
        // attachedTabs.delete(tabId) already removed it.
        const h = createHarness({
            detachImpl: async () => {
                // Simulate no onDetach event arriving (the race yuancjun hit)
            },
        });
        try {
            await h.flush();
            const ws = h.sockets[0];
            ws.open();
            ws.sent.length = 0;

            // Attach tab 757718892 via cdp.send
            ws.receive({ id: 'req_1', method: 'cdp.send', params: { tabId: 757718892, method: 'Page.enable' } });
            await h.flush();
            expect(ws.sent).toContainEqual({ type: 'status', attachedTabs: [757718892] });
            ws.sent.length = 0;

            // Now close tab 757718892
            ws.receive({ id: 'req_2', method: 'tabs.close', params: { tabId: 757718892 } });
            await h.flush();

            const statusFrames = ws.sent.filter((m): m is { type: string; attachedTabs: number[] } => (m as { type?: string }).type === 'status');
            expect(statusFrames.length).toBeGreaterThanOrEqual(1);
            expect(statusFrames.at(-1)?.attachedTabs).toEqual([]);
            expect(ws.sent).toContainEqual({ id: 'req_2', result: { success: true, tabId: 757718892 } });
        } finally {
            h.cleanup();
        }
    });

    it('still removes tabId from attachedTabs and broadcasts status when chrome.tabs.remove throws', async () => {
        const h = createHarness({
            detachImpl: async () => {},
            removeTabImpl: async tabId => {
                throw new Error(`No tab with id: ${tabId}.`);
            },
        });
        try {
            await h.flush();
            const ws = h.sockets[0];
            ws.open();

            ws.receive({ id: 'req_1', method: 'debugger.attach', params: { tabId: 757718888 } });
            await h.flush();
            ws.sent.length = 0;

            ws.receive({ id: 'req_2', method: 'tabs.close', params: { tabId: 757718888 } });
            await h.flush();

            const statusFrames = ws.sent.filter((m): m is { type: string; attachedTabs: number[] } => (m as { type?: string }).type === 'status');
            expect(statusFrames.at(-1)?.attachedTabs).toEqual([]);
            expect(ws.sent).toContainEqual({ id: 'req_2', error: { message: 'No tab with id: 757718888.' } });
        } finally {
            h.cleanup();
        }
    });

    it('ignores late onclose from an old replaced WebSocket so the new socket stays usable (Issue 1)', async () => {
        const h = createHarness();
        try {
            await h.flush();
            const first = h.sockets[0];
            first.open();

            // User/popup triggers reconnect (creates socket #2)
            let ack: unknown;
            h.runtimeMessageListeners[0]({ type: 'reconnect' }, {}, r => {
                ack = r;
            });
            expect(ack).toEqual({ ok: true });
            await h.flush();

            expect(h.sockets.length).toBe(2);
            const second = h.sockets[1];
            second.open();
            second.sent.length = 0;

            // Old socket's asynchronous onclose fires AFTER second socket opened.
            // Previously this clobbered global `ws = null`, silently dropping every reply!
            first.triggerClose(1000, 'Manual disconnect');
            await h.flush();

            second.receive({ id: 'req_tabs', method: 'tabs.list', params: {} });
            await h.flush();
            expect(second.sent).toContainEqual({ id: 'req_tabs', result: [] });
        } finally {
            h.cleanup();
        }
    });

    it('replies pong to server ping and forces reconnect from keepalive alarm when pong goes stale', async () => {
        const h = createHarness();
        try {
            await h.flush();
            const first = h.sockets[0];
            first.open();
            first.sent.length = 0;

            // Server ping gets immediate pong and refreshes lastPongTime
            h.advanceTime(30_000);
            first.receive({ type: 'ping' });
            await h.flush();
            expect(first.sent).toContainEqual({ type: 'pong' });

            // Alarm within 60s of last activity sends ping without closing
            h.advanceTime(25_000);
            first.sent.length = 0;
            h.alarmListeners[0]({ name: 'alma-keepalive' });
            await h.flush();
            expect(h.sockets.length).toBe(1);
            expect(first.sent).toContainEqual({ type: 'ping' });

            // Advance past 60s with no server response -> alarm detects stale socket and reconnects
            h.advanceTime(40_000);
            h.alarmListeners[0]({ name: 'alma-keepalive' });
            await h.flush();
            expect(first.closedWith).not.toBeNull();
            expect(h.sockets.length).toBe(2);
        } finally {
            h.cleanup();
        }
    });
});
