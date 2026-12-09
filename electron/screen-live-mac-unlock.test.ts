import { EventEmitter } from 'node:events';
import { afterAll, afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { WebSocket } from 'ws';

const realPlatform = process.platform;
const h = vi.hoisted(() => {
    Object.defineProperty(process, 'platform', { value: 'darwin' });
    const display = { id: 1, label: 'Display 1', internal: true, bounds: { x: 0, y: 0, width: 1440, height: 900 }, scaleFactor: 2 };
    const state = {
        locked: true,
        wakeCalls: 0,
        sessionCalls: 0,
        unlockOutcome: 'unlocked' as 'unlocked' | 'not_locked' | 'still_locked',
    };
    return { display, state };
});

vi.mock('./headless/electron-shim', () => ({
    desktopCapturer: { getSources: async () => [] },
    powerSaveBlocker: { start: () => 1, isStarted: () => false, stop() {} },
    screen: { getAllDisplays: () => [h.display], getPrimaryDisplay: () => h.display },
    systemPreferences: { getMediaAccessStatus: () => 'granted' },
}));

vi.mock('./iab-rtc-bridge', () => ({
    iabRtcBridge: {
        available: false,
        whenAvailable: async () => false,
        videoCodecs: ['video/H264'],
        motion: false,
        virtualDisplays: false,
        onVirtualDisplays: () => () => undefined,
    },
}));

vi.mock('./tools/computerUseManager', () => {
    class ComputerUseError extends Error {}
    return {
        ComputerUseError,
        computerUseManager: {
            isAvailable: () => true,
            sessionState: async (wake = false) => {
                h.state.sessionCalls += 1;
                if (wake) h.state.wakeCalls += 1;
                return { locked: h.state.locked };
            },
            unlockScreen: async () => {
                if (h.state.unlockOutcome === 'unlocked') h.state.locked = false;
                return { ok: h.state.unlockOutcome !== 'still_locked', outcome: h.state.unlockOutcome, locked: h.state.locked };
            },
            lockScreen: async () => {
                h.state.locked = true;
                return { ok: true };
            },
            shotDisplay: async () => ({ path: '', width: 1440, height: 900, data: Buffer.from('frame').toString('base64') }),
            remoteClipboard: async () => ({ text: '', changeCount: 0 }),
            remoteFocus: async () => ({ editable: false, secure: false }),
            remoteInput: async () => ({ ok: true }),
            remoteCursor: async () => ({ ok: true }),
        },
    };
});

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
}

beforeEach(() => {
    vi.useFakeTimers();
    h.state.locked = true;
    h.state.wakeCalls = 0;
    h.state.sessionCalls = 0;
    h.state.unlockOutcome = 'unlocked';
});

afterEach(() => {
    vi.useRealTimers();
});

afterAll(() => {
    Object.defineProperty(process, 'platform', { value: realPlatform });
});

describe('macOS remote auto-unlock (screen-live)', () => {
    it('does not issue a duplicate wake sessionState when connecting to a locked Mac, and flips locked=false immediately on unlock', async () => {
        const ws = new FakeWs();
        attachScreenLiveSocket(ws as unknown as WebSocket, {});
        await vi.advanceTimersByTimeAsync(100);
        expect(ws.lastStatus()).toMatchObject({ bound: true, locked: true });
        expect(h.state.wakeCalls).toBe(1);

        const sessionBefore = h.state.sessionCalls;
        ws.phone({ type: 'unlock', password: 'secret' });
        await vi.advanceTimersByTimeAsync(10);
        expect(ws.out.filter(m => m.type === 'unlock_result').at(-1)).toMatchObject({ ok: true, outcome: 'unlocked' });
        // Status already reports locked: false without waiting for the 1500ms lock poll or an extra sessionState call.
        expect(ws.lastStatus()).toMatchObject({ locked: false });
        expect(h.state.sessionCalls).toBe(sessionBefore);
        ws.phone({ type: 'leave' });
        ws.emit('close');
    });
});
