import { EventEmitter } from 'node:events';
import { afterAll, afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { WebSocket } from 'ws';

// Windows behind its lock screen, through a whole /ws/screen session: the
// native app's capture answers `locked` (sl_winscreen.go errSlwLocked) until
// the person unlocks it at the computer. A phone that was watching, or one
// that opens the screen while it is locked, must hear so for as long as it
// lasts — not once, then a status that reads as a working screen — and hear
// when it is over (X: @LinChristi58144: "电脑锁屏后，无法连接").

const realPlatform = process.platform;
const h = vi.hoisted(() => {
    Object.defineProperty(process, 'platform', { value: 'win32' });
    const display = { id: 1, label: 'Display 1', internal: true, bounds: { x: 0, y: 0, width: 1920, height: 1080 }, scaleFactor: 1 };
    const state = {
        locked: false,
        shots: 0,
        sessions: [] as Array<{ opts: Record<string, any>; frames: number; closed: boolean }>,
        rtc: false,
        sources: [] as Array<{ id: string; name: string; display_id: string }>,
        widths: [] as number[],
    };
    return { display, state };
});

const LOCKED = "Windows is showing its lock screen or a security prompt, which can't be seen or controlled remotely. Unlock it at the computer";

vi.mock('./headless/electron-shim', () => ({
    desktopCapturer: { getSources: async () => h.state.sources },
    powerSaveBlocker: { start: () => 1, isStarted: () => false, stop() {} },
    screen: { getAllDisplays: () => [h.display], getPrimaryDisplay: () => h.display },
    systemPreferences: { getMediaAccessStatus: () => 'granted' },
}));

vi.mock('./screen-windows', async () => {
    const { NativeScreenError } = await import('./window-capture-native-host');
    return {
        openWindowsScreen: async () => ({
            shot: async (o: { maxWidth: number }) => {
                h.state.shots += 1;
                h.state.widths.push(o.maxWidth);
                if (h.state.locked) throw new NativeScreenError(LOCKED, 'locked');
                return { data: Buffer.from('jpeg').toString('base64'), width: 1920, height: 1080 };
            },
            input: async () => undefined,
            displays: async () => [{ id: 1, name: 'Display 1', width: 1920, height: 1080, x: 0, y: 0, scale: 1, primary: true }],
            close: () => undefined,
            honorsCursor: true,
        }),
        windowsDisplays: async () => [],
    };
});

vi.mock('./iab-rtc-bridge', () => ({
    iabRtcBridge: {
        get available() {
            return h.state.rtc;
        },
        videoCodecs: ['video/H264'],
        motion: false,
        virtualDisplays: false,
        onVirtualDisplays: () => () => undefined,
        async createSession(opts: Record<string, any>) {
            const rec = { opts, frames: 0, closed: false };
            h.state.sessions.push(rec);
            return {
                id: `s${h.state.sessions.length}`,
                sendFrame: () => {
                    rec.frames += 1;
                },
                answer() {},
                addIce() {},
                update() {},
                close: () => {
                    rec.closed = true;
                },
            };
        },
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
                    throw new Error('no helper on Windows');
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
        this.out.push(JSON.parse(data));
    }
    phone(m: Record<string, unknown>) {
        this.emit('message', Buffer.from(JSON.stringify(m)));
    }
    lastStatus() {
        return this.out.filter(m => m.type === 'status').at(-1)!;
    }
    /** What the phone heard, a line each, a run of the same line counted. */
    log() {
        const lines: string[] = [];
        let last = '';
        let n = 0;
        const flush = () => {
            if (n) lines.push(n > 1 ? `${last} ×${n}` : last);
        };
        for (const m of this.out) {
            const line =
                m.type === 'status'
                    ? `status bound=${m.bound}${m.unlockAtComputer !== undefined ? ` unlockAtComputer=${m.unlockAtComputer}` : ''}${m.error ? ` error="${m.error}"` : ''}`
                    : m.type === 'error'
                      ? `error code=${m.code ?? '-'} "${m.message}"`
                      : `${m.type}${m.state ? ` ${m.state}` : ''}`;
            if (line === last) {
                n += 1;
                continue;
            }
            flush();
            last = line;
            n = 1;
        }
        flush();
        return lines;
    }
}

const ms = (n: number) => vi.advanceTimersByTimeAsync(n);

beforeEach(() => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout', 'setInterval', 'clearInterval', 'Date'] });
    h.state.locked = false;
    h.state.shots = 0;
    h.state.sessions = [];
    h.state.rtc = false;
    h.state.sources = [];
    h.state.widths = [];
});

afterEach(() => {
    vi.useRealTimers();
});

afterAll(() => {
    Object.defineProperty(process, 'platform', { value: realPlatform });
});

describe('Windows behind its lock screen (screen-live)', () => {
    it('a phone watching hears the lock for as long as it lasts, and when it is over', async () => {
        const ws = new FakeWs();
        attachScreenLiveSocket(ws as unknown as WebSocket, {});
        await ms(1000);
        expect(ws.out.some(m => m.type === 'frame')).toBe(true);
        expect(ws.lastStatus()).toMatchObject({ bound: true, unlockAtComputer: false });

        // Win+L at the computer.
        h.state.locked = true;
        await ms(1500);
        expect(ws.out.filter(m => m.type === 'error')).toEqual([{ type: 'error', message: LOCKED, code: 'locked' }]);
        expect(ws.lastStatus()).toMatchObject({ bound: true, unlockAtComputer: true, error: LOCKED });

        // Anything that sends the status again (the phone's video, a
        // display change) still says so.
        ws.phone({ type: 'mouse_mode', phone: true });
        await ms(30_000);
        expect(ws.lastStatus()).toMatchObject({ unlockAtComputer: true, error: LOCKED });
        // It keeps looking, so the picture comes back by itself.
        const shots = h.state.shots;
        await ms(10_000);
        expect(h.state.shots).toBeGreaterThan(shots);

        // Unlocked at the computer.
        h.state.locked = false;
        await ms(6_000);
        expect(ws.lastStatus()).toMatchObject({ bound: true, unlockAtComputer: false });
        expect(ws.lastStatus().error).toBeUndefined();
        expect(ws.out.at(-1)!.type).toBe('frame');
        console.log(`[windows-lock] watching, locked, unlocked:\n  ${ws.log().join('\n  ')}`);
        ws.emit('close');
    });

    it('a phone that opens the screen of a locked computer is told so, and a video that connects does not take it back', async () => {
        h.state.locked = true;
        h.state.rtc = true;
        const ws = new FakeWs();
        attachScreenLiveSocket(ws as unknown as WebSocket, {});
        ws.phone({ type: 'rtc_start', view: { w: 1080, h: 2400 } });
        await ms(1000);
        expect(ws.lastStatus()).toMatchObject({ bound: true, unlockAtComputer: true, error: LOCKED });

        // The video (the native app's canvas source on Windows) connects.
        const s = h.state.sessions.at(-1)!;
        s.opts.handlers.onState('connected');
        await ms(100);
        expect(ws.lastStatus()).toMatchObject({ unlockAtComputer: true, error: LOCKED });

        h.state.locked = false;
        await ms(6_000);
        expect(ws.lastStatus()).toMatchObject({ unlockAtComputer: false });
        expect(ws.lastStatus().error).toBeUndefined();
        expect(s.frames).toBeGreaterThan(0);
        console.log(`[windows-lock] opened while locked, video connected, unlocked:\n  ${ws.log().join('\n  ')}`);
        ws.emit('close');
    });

    it("the app's own capture streams the display, and a tiny shot still tells the lock (X: @Tomyu_2034)", async () => {
        // A native app that grabs the monitor itself lists it.
        h.state.rtc = true;
        h.state.sources = [{ id: 'screen:1:0', name: 'Display 1', display_id: '1' }];
        const ws = new FakeWs();
        attachScreenLiveSocket(ws as unknown as WebSocket, {});
        ws.phone({ type: 'rtc_start', view: { w: 1080, h: 2400 } });
        await ms(1000);
        const s = h.state.sessions.at(-1)!;
        expect(s.opts.source).toMatchObject({ kind: 'display', id: 'screen:1:0' });
        s.opts.handlers.onSource('display', 1920, 1080, false, false);
        s.opts.handlers.onState('connected');
        await ms(100);
        expect(ws.lastStatus()).toMatchObject({ bound: true, unlockAtComputer: false });

        // No more screenshots for the video: only a probe now and then.
        const frames = s.frames;
        h.state.widths = [];
        await ms(5_000);
        expect(s.frames).toBe(frames);
        expect(h.state.widths.length).toBeGreaterThan(0);
        // The JPEG pump took 8 a second (40 here); a probe every 500ms.
        expect(h.state.widths.length).toBeLessThanOrEqual(12);
        expect(Math.max(...h.state.widths)).toBeLessThanOrEqual(32);

        h.state.locked = true;
        await ms(1_500);
        expect(ws.lastStatus()).toMatchObject({ unlockAtComputer: true, error: LOCKED });

        h.state.locked = false;
        await ms(1_500);
        expect(ws.lastStatus()).toMatchObject({ unlockAtComputer: false });
        expect(ws.lastStatus().error).toBeUndefined();
        expect(s.frames).toBe(frames);
        ws.emit('close');
    });
});
