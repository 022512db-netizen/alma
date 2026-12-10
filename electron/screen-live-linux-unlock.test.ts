import { EventEmitter } from 'node:events';
import { afterAll, afterEach, beforeEach, describe, expect, it, type MockInstance, vi } from 'vitest';
import type { WebSocket } from 'ws';

// A Linux desktop behind its lock screen (Discord: tangcuyu): the lock
// screen can't be grabbed, but it takes keys, so the phone's {type:'unlock'}
// types the password in and Return, and the picture coming back is the
// answer — the phone can remember the password as it does for a Mac.

const realPlatform = process.platform;
const h = vi.hoisted(() => {
    Object.defineProperty(process, 'platform', { value: 'linux' });
    const display = { id: 1, label: 'Display 1', internal: true, bounds: { x: 0, y: 0, width: 1920, height: 1080 }, scaleFactor: 1 };
    const state = {
        helperCalls: [] as string[],
        shots: 0,
        /** What the screen's shot throws, when it does. */
        shotError: null as Error | null,
        inputs: [] as Record<string, unknown>[],
        /** The password that opens the lock screen. */
        password: 'hunter2',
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
    input: async (args: Record<string, unknown>) => {
        h.state.inputs.push({ kind: args.kind, text: args.text, key: args.key });
        const typed = h.state.inputs.filter(i => i.kind === 'text').at(-1)?.text;
        if (args.kind === 'key' && args.key === 'return' && typed === h.state.password) h.state.shotError = null;
    },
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

let warn: MockInstance<typeof console.warn>;
beforeEach(() => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout', 'setInterval', 'clearInterval', 'Date'] });
    h.state.helperCalls = [];
    h.state.shots = 0;
    h.state.shotError = null;
    h.state.inputs = [];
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


const lockedError = () => Object.assign(new Error('The computer is locked.'), { code: 'locked' });
const results = (ws: FakeWs) => ws.out.filter(m => m.type === 'unlock_result');

describe('a Linux lock screen unlocked from the phone (screen-live)', () => {
    it('is said to take a typed password, and the password typed in unlocks it', async () => {
        h.state.open = async () => x11Screen();
        const ws = phoneOpens();
        await ms(1_000);
        h.state.shotError = lockedError();
        await ms(3_000);
        expect(ws.lastStatus()).toMatchObject({ unlockAtComputer: true, typeToUnlock: true, typeUnlock: true });

        ws.phone({ type: 'unlock', password: 'hunter2' });
        await ms(3_000);
        expect(h.state.inputs).toEqual([
            { kind: 'text', text: 'hunter2', key: undefined },
            { kind: 'key', text: undefined, key: 'return' },
        ]);
        expect(results(ws)).toEqual([{ type: 'unlock_result', ok: true, outcome: 'unlocked' }]);
        expect(ws.lastStatus()?.typeUnlock).toBeUndefined();
        expect(h.state.helperCalls).toEqual([]);
        ws.emit('close');
    });

    it('a wrong password leaves it locked and says so', async () => {
        h.state.open = async () => x11Screen();
        const ws = phoneOpens();
        await ms(1_000);
        h.state.shotError = lockedError();
        await ms(3_000);
        ws.phone({ type: 'unlock', password: 'wrong' });
        await ms(10_000);
        expect(results(ws)).toEqual([{ type: 'unlock_result', ok: false, outcome: 'still_locked' }]);
        expect(ws.lastStatus()).toMatchObject({ typeUnlock: true });
        ws.emit('close');
    });

    it('a computer that is not locked has nothing typed into it', async () => {
        h.state.open = async () => x11Screen();
        const ws = phoneOpens();
        await ms(2_000);
        ws.phone({ type: 'unlock', password: 'hunter2' });
        await ms(1_000);
        expect(h.state.inputs).toEqual([]);
        expect(results(ws)).toEqual([{ type: 'unlock_result', ok: true, outcome: 'not_locked' }]);
        ws.emit('close');
    });
});
