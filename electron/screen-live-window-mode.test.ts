import { EventEmitter } from 'node:events';
import { afterAll, beforeEach, describe, expect, it, vi } from 'vitest';
import type { WebSocket } from 'ws';

// Regression tests for single-window remote desktop (?window=<id>):
// 2026-12-08: macChrome.read() sent a premature `status` (desktop dimensions,
// no `window` field) before focusWindow + the first shotWindow populated
// windowInfo. The phone answered with rtc_start immediately, and startRtc()
// gated windowSource() on `win && windowId !== undefined`, falling through
// to displaySource() and streaming the entire desktop under the window's title.

const realPlatform = process.platform;
const h = vi.hoisted(() => {
    Object.defineProperty(process, 'platform', { value: 'darwin' });
    const mac = { id: 372, label: 'Yosei', internal: true, bounds: { x: 0, y: 0, width: 1440, height: 900 }, scaleFactor: 2 };
    const state = {
        displays: [mac] as Array<typeof mac>,
        sources: [
            { id: 'screen:372:0', name: 'Entire Screen', display_id: '372' },
            { id: 'window:76716:0', name: 'magpie', display_id: '' },
        ] as Array<{ id: string; name: string; display_id: string }>,
        chrome: { menuBar: true, dock: true } as { menuBar: boolean; dock: boolean } | null,
        locked: false,
        focus: null as null | Promise<unknown>,
        focusCalls: [] as number[],
        shotWindow: null as null | (() => Promise<any>),
        shotWindowCalls: 0,
        remoteInputs: [] as Record<string, unknown>[],
        sessions: [] as Array<{ opts: Record<string, any>; updates: Record<string, unknown>[]; closed: boolean }>,
    };
    return { mac, state };
});

vi.mock('./headless/electron-shim', () => ({
    desktopCapturer: {
        getSources: async (opts: { types?: string[] }) => {
            const types = opts?.types ?? ['screen', 'window'];
            return h.state.sources.filter(s => types.some(t => s.id.startsWith(`${t}:`)));
        },
    },
    powerSaveBlocker: { start: () => 1, isStarted: () => false, stop() {} },
    screen: { getAllDisplays: () => h.state.displays, getPrimaryDisplay: () => h.mac },
    systemPreferences: { getMediaAccessStatus: () => 'granted' },
}));

vi.mock('./screen-mac-chrome', () => ({
    MacChromeControl: class {
        changed = false;
        async read() {
            return h.state.chrome;
        }
        async set(want: Record<string, boolean>) {
            return { menuBar: true, dock: true, ...want };
        }
        async restore() {}
    },
}));

vi.mock('./iab-rtc-bridge', () => ({
    iabRtcBridge: {
        available: true,
        videoCodecs: ['video/H264'],
        motion: false,
        virtualDisplays: true,
        onVirtualDisplays: () => () => undefined,
        async virtualDisplay() {
            return null;
        },
        async createSession(opts: Record<string, any>) {
            const rec = { opts, updates: [] as Record<string, unknown>[], closed: false };
            h.state.sessions.push(rec);
            return {
                id: `s${h.state.sessions.length}`,
                sendFrame() {},
                answer() {},
                addIce() {},
                update: (l: Record<string, unknown>) => rec.updates.push(l),
                close: () => {
                    rec.closed = true;
                },
            };
        },
    },
}));

const defaultWindowShot = () =>
    Promise.resolve({
        path: '',
        data: Buffer.from('win-jpeg').toString('base64'),
        width: 993,
        height: 779,
        window: { app: 'magpie', title: 'magpie', bundleId: 'ai.usemagpie.app', width: 993, height: 779, displayId: 372 },
    });

vi.mock('./tools/computerUseManager', () => {
    class ComputerUseError extends Error {}
    const computerUseManager = new Proxy(
        {},
        {
            get: (_t, prop) => {
                if (prop === 'isAvailable') return () => true;
                if (prop === 'sessionState') return async () => ({ locked: h.state.locked });
                if (prop === 'focusWindow')
                    return (wid: number) => {
                        h.state.focusCalls.push(wid);
                        return h.state.focus ?? Promise.resolve({});
                    };
                if (prop === 'shotWindow')
                    return () => {
                        h.state.shotWindowCalls += 1;
                        return (h.state.shotWindow ?? defaultWindowShot)();
                    };
                if (prop === 'remoteInput')
                    return async (args: Record<string, unknown>) => {
                        h.state.remoteInputs.push(args);
                        return { ok: true };
                    };
                if (prop === 'unlockScreen')
                    return async () => {
                        h.state.locked = false;
                        return { outcome: 'unlocked' };
                    };
                if (prop === 'remoteFocus') return async () => ({ editable: false, secure: false });
                if (prop === 'remoteCursor') return async () => ({ ok: true });
                return async () => {
                    throw new Error(`unexpected helper call: ${String(prop)}`);
                };
            },
        }
    );
    return { computerUseManager, ComputerUseError, isRetryableComputerUseError: () => false };
});

vi.mock('./system-clipboard', () => ({
    clipboardIsTransient: () => false,
    readClipboardText: async () => '',
    writeClipboardText: async () => undefined,
}));
vi.mock('./screenLockSetting', () => ({ readScreenLockSetting: () => 'on' }));
vi.mock('./pip/computerUseActivityClock', () => ({ msSinceLastComputerUseAction: () => 1e9 }));

const { attachScreenLiveSocket } = await import('./screen-live');

class FakeWs extends EventEmitter {
    readonly OPEN = 1;
    readyState = 1;
    bufferedAmount = 0;
    out: Record<string, any>[] = [];
    send(data: string) {
        this.out.push(JSON.parse(data));
    }
    phone(m: Record<string, unknown>) {
        this.emit('message', Buffer.from(JSON.stringify(m)));
    }
    statuses() {
        return this.out.filter(m => m.type === 'status');
    }
}

const settle = async () => {
    for (let i = 0; i < 20; i++) await new Promise(r => setImmediate(r));
};

beforeEach(() => {
    h.state.displays = [h.mac];
    h.state.sources = [
        { id: 'screen:372:0', name: 'Entire Screen', display_id: '372' },
        { id: 'window:76716:0', name: 'magpie', display_id: '' },
    ];
    h.state.chrome = { menuBar: true, dock: true };
    h.state.locked = false;
    h.state.focus = null;
    h.state.focusCalls = [];
    h.state.shotWindow = null;
    h.state.shotWindowCalls = 0;
    h.state.remoteInputs = [];
    h.state.sessions = [];
});

afterAll(() => {
    Object.defineProperty(process, 'platform', { value: realPlatform });
});

describe('single-window remote desktop (screen-live)', () => {
    it('holds the initial status when macChrome.read() finishes before the first shotWindow', async () => {
        let releaseFocus!: () => void;
        h.state.focus = new Promise<void>(r => (releaseFocus = r));

        const ws = new FakeWs();
        attachScreenLiveSocket(ws as unknown as WebSocket, { windowId: 76716 });
        await settle();

        // macChrome.read() has already resolved, yet no desktop-shaped status went out.
        expect(ws.statuses()).toHaveLength(0);

        releaseFocus();
        await new Promise(r => setTimeout(r, 25));
        await settle();

        expect(ws.statuses().length).toBeGreaterThanOrEqual(1);
        expect(ws.statuses()[0]).toMatchObject({
            bound: true,
            width: 993,
            height: 779,
            window: { id: 76716, app: 'magpie', title: 'magpie' },
            macChrome: { menuBar: true, dock: true },
        });
        ws.emit('close');
    });

    it('uses windowSource (never displaySource) even when rtc_start arrives before windowInfo', async () => {
        let releaseFocus!: () => void;
        h.state.focus = new Promise<void>(r => (releaseFocus = r));

        const ws = new FakeWs();
        attachScreenLiveSocket(ws as unknown as WebSocket, { windowId: 76716 });
        ws.phone({ type: 'rtc_start', audio: true, view: { w: 1146, h: 2034 } });
        await settle();

        expect(h.state.sessions).toHaveLength(1);
        const s = h.state.sessions[0];
        expect(s.opts.source).toMatchObject({ kind: 'display', id: 'window:76716:0' });

        // Once native window video connects before the first shotWindow, the probe still
        // fetches windowInfo, sends status.window, and refits the capture to the window.
        s.opts.handlers.onSource('display', 1146, 898, true, true);
        s.opts.handlers.onState('connected');
        releaseFocus();
        await new Promise(r => setTimeout(r, 25));
        await settle();

        expect(h.state.shotWindowCalls).toBeGreaterThanOrEqual(1);
        expect(ws.statuses().at(-1)).toMatchObject({
            width: 993,
            height: 779,
            window: { id: 76716, app: 'magpie' },
        });
        expect(s.updates.some(u => u.sourceWidth === 1986 && u.sourceHeight === 1558)).toBe(true);
        ws.emit('close');
    });

    it('falls back to canvas (never displaySource) when the requested window is not in desktopCapturer sources', async () => {
        h.state.sources = [{ id: 'screen:372:0', name: 'Entire Screen', display_id: '372' }];
        h.state.focus = new Promise(() => undefined);

        const ws = new FakeWs();
        attachScreenLiveSocket(ws as unknown as WebSocket, { windowId: 76716 });
        ws.phone({ type: 'rtc_start', view: { w: 1146, h: 2034 } });
        await settle();

        expect(h.state.sessions).toHaveLength(1);
        expect(h.state.sessions[0].opts.source).toBeUndefined();
        ws.emit('close');
    });

    it('keeps targeting the requested window for rtc_start right after unlocking a locked Mac', async () => {
        h.state.locked = true;
        h.state.focus = new Promise(() => undefined);

        const ws = new FakeWs();
        attachScreenLiveSocket(ws as unknown as WebSocket, { windowId: 76716 });
        await settle();
        expect(ws.statuses().at(-1)).toMatchObject({ locked: true });

        ws.phone({ type: 'unlock', password: 'secret' });
        await settle();
        ws.phone({ type: 'rtc_start', view: { w: 1146, h: 2034 } });
        await settle();

        expect(h.state.sessions).toHaveLength(1);
        expect(h.state.sessions[0].opts.source).toMatchObject({ kind: 'display', id: 'window:76716:0' });
        ws.emit('close');
    });

    it('routes input to windowId and blocks focus_window before windowInfo arrives', async () => {
        h.state.focus = new Promise(() => undefined);

        const ws = new FakeWs();
        attachScreenLiveSocket(ws as unknown as WebSocket, { windowId: 76716 });
        await settle();

        ws.phone({ type: 'pointer', action: 'click', x: 0.5, y: 0.5 });
        ws.phone({ type: 'focus_window', id: 99999 });
        await settle();

        expect(h.state.remoteInputs).toEqual([
            expect.objectContaining({ kind: 'pointer', action: 'click', window_id: 76716 }),
        ]);
        expect(h.state.focusCalls).toEqual([76716]);
        ws.emit('close');
    });

    it('cancels an in-flight startRtc when the requested window closes before ICE finishes', async () => {
        let rejectFocus!: (e: Error) => void;
        let resolveIce!: (servers: Array<{ urls: string }>) => void;
        h.state.focus = new Promise((_, reject) => (rejectFocus = reject));

        const ws = new FakeWs();
        attachScreenLiveSocket(ws as unknown as WebSocket, {
            windowId: 76716,
            iceServers: () => new Promise(r => (resolveIce = r)),
        });
        ws.phone({ type: 'rtc_start', view: { w: 1146, h: 2034 } });
        await settle();

        rejectFocus(Object.assign(new Error('window_closed'), { code: 'window_closed' }));
        await settle();
        resolveIce([{ urls: 'stun:stun.cloudflare.com:3478' }]);
        await settle();

        expect(h.state.sessions).toHaveLength(0);
        expect(ws.statuses().some(m => m.windowClosed === true)).toBe(true);
        ws.emit('close');
    });
});
