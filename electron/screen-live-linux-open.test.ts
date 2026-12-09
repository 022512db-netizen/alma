import { EventEmitter } from 'node:events';
import { afterAll, afterEach, beforeEach, describe, expect, it, type MockInstance, vi } from 'vitest';
import type { WebSocket } from 'ws';

// A Linux desktop's screen through a whole /ws/screen session, while it is
// being opened (a standalone alma-server waits 2 s for the app, then opens
// the X display itself) and when it can't be opened or grabbed. X:
// @shenggxhz (alma-server on Linux aarch64, GNOME on Xorg): the phone stayed
// black and the log said only "capture failed: computer-use is macOS only" —
// the phone's first rtc_quality ran the pump before the screen was open, the
// pump fell through to the Mac's helper, and that first failure muted every
// later one, so what kept the picture away was never said.

const realPlatform = process.platform;
const h = vi.hoisted(() => {
    Object.defineProperty(process, 'platform', { value: 'linux' });
    const display = { id: 1, label: 'Display 1', internal: true, bounds: { x: 0, y: 0, width: 1920, height: 1080 }, scaleFactor: 1 };
    const state = {
        helperCalls: [] as string[],
        shots: 0,
        /** What the screen's shot throws, when it does. */
        shotError: null as Error | null,
        open: null as null | (() => Promise<unknown>),
    };
    return { display, state };
});

vi.mock('./headless/electron-shim', () => ({
    desktopCapturer: { getSources: async () => [] },
    nativeImage: {},
    powerMonitor: { getSystemIdleState: () => 'active', on() {}, removeListener() {} },
    powerSaveBlocker: { start: () => 1, isStarted: () => false, stop() {} },
    screen: { getAllDisplays: () => [h.display], getPrimaryDisplay: () => h.display },
    systemPreferences: { getMediaAccessStatus: () => 'granted' },
}));

const x11Screen = () => ({
    shot: async () => {
        h.state.shots += 1;
        if (h.state.shotError) throw h.state.shotError;
        return { data: Buffer.from(`jpeg-${h.state.shots}`).toString('base64'), width: 1920, height: 1080 };
    },
    input: async () => undefined,
    displays: async () => [{ id: 0, name: 'DP-1', width: 1920, height: 1080, scale: 1, primary: true }],
    close: () => undefined,
    honorsCursor: true,
});

vi.mock('./screen-linux', async importActual => ({
    ...(await importActual<typeof import('./screen-linux')>()),
    openLinuxScreen: () => h.state.open!(),
    linuxSessionLocked: async () => false,
}));

vi.mock('./iab-rtc-bridge', () => ({
    iabRtcBridge: {
        available: false,
        whenAvailable: async () => false,
        videoCodecs: [],
        motion: false,
        virtualDisplays: false,
        onVirtualDisplays: () => () => undefined,
    },
}));

vi.mock('./tools/computerUseManager', () => {
    class ComputerUseError extends Error {}
    const computerUseManager = new Proxy(
        {},
        {
            get: (_t, prop) => {
                if (prop === 'isAvailable') return () => false;
                return async () => {
                    h.state.helperCalls.push(String(prop));
                    throw new Error('computer-use is macOS only (v1).');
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
vi.mock('./screenLockSetting', () => ({ readScreenLockSetting: async () => 'unknown' }));
vi.mock('./pip/computerUseActivityClock', () => ({ msSinceLastComputerUseAction: () => 1e9 }));

const { attachScreenLiveSocket } = await import('./screen-live');

class FakeWs extends EventEmitter {
    readonly OPEN = 1;
    readyState = 1;
    bufferedAmount = 0;
    out: Record<string, any>[] = [];
    send(data: string) {
        const msg = JSON.parse(data);
        this.out.push(msg);
        if (msg.type === 'frame' && typeof msg.seq === 'number') this.phone({ type: 'frame_ack', frame: msg.seq });
    }
    phone(m: Record<string, unknown>) {
        this.emit('message', Buffer.from(JSON.stringify(m)));
    }
    lastStatus() {
        return this.out.filter(m => m.type === 'status').at(-1);
    }
    errors() {
        return this.out.filter(m => m.type === 'error').map(m => m.message as string);
    }
    frames() {
        return this.out.filter(m => m.type === 'frame').length;
    }
}

const ms = (n: number) => vi.advanceTimersByTimeAsync(n);
/** The phone as it opens the screen: its view size and preset at once (ScreenLiveModel sendQuality). */
const phoneOpens = () => {
    const ws = new FakeWs();
    attachScreenLiveSocket(ws as unknown as WebSocket, {});
    ws.phone({ type: 'rtc_quality', view: { w: 1179, h: 2556 }, quality: { maxShort: 1080 } });
    return ws;
};
const after = <T,>(delay: number, value: () => T) => () => new Promise<T>(resolve => setTimeout(() => resolve(value()), delay));

let warn: MockInstance<typeof console.warn>;
beforeEach(() => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout', 'setInterval', 'clearInterval', 'Date'] });
    h.state.helperCalls = [];
    h.state.shots = 0;
    h.state.shotError = null;
    h.state.open = null;
    warn = vi.spyOn(console, 'warn').mockImplementation(() => undefined);
});

afterEach(() => {
    warn.mockRestore();
    vi.useRealTimers();
});

afterAll(() => {
    Object.defineProperty(process, 'platform', { value: realPlatform });
});

const warned = (): string[] => warn.mock.calls.map(c => c.map(String).join(' '));

describe('a Linux screen being opened (screen-live)', () => {
    it("waits for the X display while it opens, never asking the Mac's helper, then streams", async () => {
        // The 2 s grace for the app, then the server's own X11 grab.
        h.state.open = after(2_500, x11Screen);
        const ws = phoneOpens();
        await ms(2_000);
        expect(h.state.helperCalls).toEqual([]);
        expect(h.state.shots).toBe(0);
        expect(ws.errors()).toEqual([]);

        await ms(2_000);
        expect(ws.lastStatus()).toMatchObject({ bound: true });
        expect(ws.lastStatus()?.error).toBeUndefined();
        expect(ws.frames()).toBeGreaterThan(0);
        expect(h.state.helperCalls).toEqual([]);
        expect(warned().some(w => w.includes('computer-use'))).toBe(false);
        ws.emit('close');
    });

    it("says why when the screen can't be opened, and keeps saying it", async () => {
        const problem = "Can't capture the X display :0: Authorization required, but no authorization protocol specified";
        h.state.open = after(2_500, () => ({ problem }));
        const ws = phoneOpens();
        await ms(3_000);
        expect(ws.lastStatus()).toMatchObject({ bound: false, error: problem });
        expect(warned().some(w => w.includes(problem))).toBe(true);

        // Whatever sends the status again still carries it, and the pump
        // never steps in with the Mac's helper.
        ws.phone({ type: 'rtc_quality', view: { w: 1179, h: 2556 } });
        ws.phone({ type: 'mouse_mode', on: true });
        await ms(20_000);
        expect(h.state.helperCalls).toEqual([]);
        expect(ws.errors()).toEqual([]);
        for (const s of ws.out.filter(m => m.type === 'status')) expect(s.error).toBe(problem);
        ws.emit('close');
    });

    it('an opening that throws is a reason too, not a screen that never comes', async () => {
        h.state.open = () => Promise.reject(new Error('connect ECONNREFUSED /tmp/.X11-unix/X0'));
        const ws = phoneOpens();
        await ms(1_000);
        expect(ws.lastStatus()).toMatchObject({ bound: false });
        expect(ws.lastStatus()?.error).toContain('connect ECONNREFUSED /tmp/.X11-unix/X0');
        expect(h.state.helperCalls).toEqual([]);
        ws.emit('close');
    });

    it('a grab that fails is heard on the phone and in the log, and so is a new failure after it', async () => {
        h.state.open = after(2_500, x11Screen);
        h.state.shotError = new Error('X error BadMatch (request 73)');
        const ws = phoneOpens();
        await ms(4_000);
        expect(ws.lastStatus()).toMatchObject({ bound: true });
        expect(ws.errors()).toEqual(['Screen capture failed: X error BadMatch (request 73)']);
        expect(warned().filter(w => w.includes('capture failed'))).toEqual(['[screen-live] capture failed: X error BadMatch (request 73)']);

        // The same failure again is not repeated; another one is said.
        await ms(3_000);
        expect(ws.errors()).toHaveLength(1);
        h.state.shotError = new Error('the X server did not answer in time');
        await ms(6_000);
        expect(ws.errors().at(-1)).toBe('Screen capture failed: the X server did not answer in time');
        expect(warned().filter(w => w.includes('capture failed'))).toHaveLength(2);

        // And once it grabs again, the picture comes.
        h.state.shotError = null;
        await ms(6_000);
        expect(ws.frames()).toBeGreaterThan(0);
        expect(h.state.helperCalls).toEqual([]);
        ws.emit('close');
    });
});
