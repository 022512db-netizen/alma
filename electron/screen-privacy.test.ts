import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { parsePrivacyReply, PrivacyScreen, type PrivacyReply } from './screen-privacy';

/** The native app's side, as sl_privacy.go answers. */
function fakeApp() {
    const calls: { on: boolean; ttlMs: number }[] = [];
    let state: PrivacyReply['state'] = 'off';
    let lifted = false;
    let unsupported = false;
    const app = {
        calls,
        lift() {
            lifted = true;
            state = 'dismissed';
        },
        unsupported() {
            unsupported = true;
        },
        get state() {
            return state;
        },
        post: async (on: boolean, ttlMs: number): Promise<PrivacyReply> => {
            calls.push({ on, ttlMs });
            if (!on) {
                state = 'off';
                lifted = false;
                return { state };
            }
            if (unsupported) return { state: 'unsupported', error: 'seen by the capture' };
            state = lifted ? 'dismissed' : 'on';
            return { state, ...(state === 'on' ? { windows: [7] } : {}) };
        },
    };
    return app;
}

describe('PrivacyScreen', () => {
    beforeEach(() => vi.useFakeTimers());
    afterEach(() => vi.useRealTimers());

    it('stays up across a socket swap, another monitor picked (Discord: Axel Burks)', async () => {
        const app = fakeApp();
        const p = new PrivacyScreen(app.post, { heartbeatMs: 3_600_000 });
        const old = {};
        const fresh = {};
        p.set(old, true);
        await p.settled();
        p.releaseLater(old, 5_000);
        await vi.advanceTimersByTimeAsync(1_000);
        p.set(fresh, true);
        await vi.advanceTimersByTimeAsync(5_000);
        await p.settled();
        expect(app.calls.every(c => c.on)).toBe(true);
        p.releaseLater(fresh, 5_000);
        await vi.advanceTimersByTimeAsync(4_999);
        expect(app.calls.at(-1)?.on).toBe(true);
        await vi.advanceTimersByTimeAsync(1);
        await p.settled();
        expect(app.calls.at(-1)?.on).toBe(false);
    });

    it('is up while a phone wants it, asked again on a heartbeat, down when it leaves', async () => {
        const app = fakeApp();
        const p = new PrivacyScreen(app.post, { heartbeatMs: 2_000, ttlMs: 8_000 });
        const phone = {};
        const heard = vi.fn();
        p.subscribe(heard);
        expect(p.stateFor(phone)).toBe('off');
        p.set(phone, true);
        expect(p.stateFor(phone)).toBe('on'); // on its way
        await p.settled();
        expect(app.calls).toEqual([{ on: true, ttlMs: 8_000 }]);
        expect(p.windows()).toEqual([7]);
        await vi.advanceTimersByTimeAsync(4_100);
        expect(app.calls.filter(c => c.on)).toHaveLength(3);
        // Asking again changes nothing.
        p.set(phone, true);
        await p.settled();
        expect(app.calls.filter(c => c.on)).toHaveLength(3);
        p.release(phone);
        await p.settled();
        expect(app.calls.at(-1)).toEqual({ on: false, ttlMs: 8_000 });
        expect(p.active).toBe(false);
        const n = app.calls.length;
        await vi.advanceTimersByTimeAsync(10_000);
        expect(app.calls).toHaveLength(n);
        expect(heard).toHaveBeenCalled();
    });

    it('stays up while another phone still wants it', async () => {
        const app = fakeApp();
        const p = new PrivacyScreen(app.post);
        const a = {};
        const b = {};
        p.set(a, true);
        p.set(b, true);
        await p.settled();
        p.set(a, false);
        await p.settled();
        expect(app.calls.some(c => !c.on)).toBe(false);
        expect(p.stateFor(a)).toBe('off');
        expect(p.stateFor(b)).toBe('on');
        p.release(b);
        await p.settled();
        expect(app.calls.at(-1)?.on).toBe(false);
    });

    it('tells the phone it was lifted at the computer, and puts it back when asked again', async () => {
        const app = fakeApp();
        const p = new PrivacyScreen(app.post, { heartbeatMs: 2_000 });
        const phone = {};
        const heard = vi.fn();
        p.subscribe(heard);
        p.set(phone, true);
        await p.settled();
        app.lift();
        await vi.advanceTimersByTimeAsync(2_100);
        await p.settled();
        expect(p.stateFor(phone)).toBe('dismissed');
        expect(p.windows()).toEqual([]);
        // The heartbeat doesn't put it back.
        await vi.advanceTimersByTimeAsync(4_100);
        expect(p.stateFor(phone)).toBe('dismissed');
        // The phone turns it on again: off, then on.
        const n = app.calls.length;
        p.set(phone, true);
        await p.settled();
        expect(app.calls.slice(n)).toEqual([
            { on: false, ttlMs: 8_000 },
            { on: true, ttlMs: 8_000 },
        ]);
        expect(p.stateFor(phone)).toBe('on');
    });

    it('answers unsupported for an app that cannot keep it out of the picture, or has no route', async () => {
        const app = fakeApp();
        app.unsupported();
        const p = new PrivacyScreen(app.post);
        const phone = {};
        p.set(phone, true);
        await p.settled();
        expect(p.stateFor(phone)).toBe('unsupported');

        const old = new PrivacyScreen(async () => {
            throw new Error('Update the Alma app on this computer to stream and control its screen');
        });
        old.set(phone, true);
        await old.settled();
        expect(old.stateFor(phone)).toBe('unsupported');
        old.release(phone);
        await old.settled();
        expect(old.stateFor(phone)).toBe('off');
    });

    it('an off while the on is in flight still takes it down', async () => {
        const app = fakeApp();
        let release!: () => void;
        const slow = async (on: boolean, ttl: number) => {
            if (on) await new Promise<void>(r => (release = r));
            return app.post(on, ttl);
        };
        const p = new PrivacyScreen(slow);
        const phone = {};
        p.set(phone, true);
        p.set(phone, false);
        release();
        await p.settled();
        expect(app.calls.at(-1)?.on).toBe(false);
        expect(app.state).toBe('off');
    });
});

describe('parsePrivacyReply', () => {
    it('reads the app answer and treats anything else as unsupported', () => {
        expect(parsePrivacyReply({ state: 'on', windows: [1, 'x', 2] })).toEqual({ state: 'on', windows: [1, 2] });
        expect(parsePrivacyReply({ state: 'dismissed' })).toEqual({ state: 'dismissed' });
        expect(parsePrivacyReply({ state: 'weird' }).state).toBe('unsupported');
        expect(parsePrivacyReply(null).state).toBe('unsupported');
    });
});
