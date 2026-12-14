import { describe, expect, it, vi } from 'vitest';
import type { VirtualDisplayInfo } from './iab-rtc-bridge';
import {
    parsePhoneSize,
    PHONE_DISPLAY_GONE,
    PHONE_DISPLAY_TAKEN,
    PHONE_RECLAIM_GAP_MS,
    PhoneDisplayReclaim,
    PhoneDisplays,
    type PhoneDisplayBridge,
} from './screen-phone-display';

function fakeBridge(fail?: string) {
    const calls: string[] = [];
    const bridge: PhoneDisplayBridge & { calls: string[]; fail?: string } = {
        calls,
        fail,
        virtualDisplays: true,
        async virtualDisplay(key, w, h): Promise<VirtualDisplayInfo | null> {
            calls.push(`${key} ${w}x${h}`);
            if (w === 0) return null;
            if (bridge.fail) throw new Error(bridge.fail);
            return { id: 7, x: 1512, y: -2 * h, width: 2 * w, height: 2 * h, scale: 2 };
        },
    };
    return bridge;
}

describe('PhoneDisplays', () => {
    it('makes, reshapes and takes away the one display', async () => {
        const b = fakeBridge();
        const d = new PhoneDisplays(b);
        const holder = { lost: vi.fn() };
        await expect(d.show('a', holder, 393, 852)).resolves.toMatchObject({ id: 7, width: 786 });
        expect(d.isPhoneDisplay(7)).toBe(true);
        await d.show('a', holder, 393, 520);
        expect(d.current?.height).toBe(1040);
        // Someone else's removal is not this one's to do.
        await d.hide('b');
        expect(d.current).not.toBeNull();
        await d.hide('a');
        expect(d.current).toBeNull();
        expect(d.isPhoneDisplay(7)).toBe(false);
        expect(b.calls).toEqual(['a 393x852', 'a 393x520', 'a 0x0']);
        expect(holder.lost).not.toHaveBeenCalled();
    });

    it('says why it could not, and keeps none', async () => {
        const b = fakeBridge('headless: no monitor');
        const d = new PhoneDisplays(b);
        await expect(d.show('a', { lost() {} }, 393, 852)).rejects.toThrow('headless: no monitor');
        expect(d.current).toBeNull();
        const off = new PhoneDisplays({ ...fakeBridge(), virtualDisplays: false });
        await expect(off.show('a', { lost() {} }, 393, 852)).rejects.toThrow(/unsupported/);
    });

    it('hands it to a second phone after the first has moved off it', async () => {
        const b = fakeBridge();
        const d = new PhoneDisplays(b);
        const order: string[] = [];
        const first = { lost: vi.fn(async () => void order.push('first left')) };
        await d.show('a', first, 393, 852);
        await d.show('b', { lost() {} }, 400, 1100);
        order.push(...b.calls.slice(1));
        expect(first.lost).toHaveBeenCalledOnce();
        expect(order).toEqual(['first left', 'b 400x1100']);
        // The first's late removal leaves the second's display alone.
        await d.hide('a');
        expect(d.current).not.toBeNull();
    });

    it('runs the changes in the order asked', async () => {
        const b = fakeBridge();
        const d = new PhoneDisplays(b);
        const h = { lost() {} };
        await Promise.all([d.show('a', h, 393, 852), d.hide('a'), d.show('a', h, 393, 600)]);
        expect(b.calls).toEqual(['a 393x852', 'a 0x0', 'a 393x600']);
        expect(d.current?.height).toBe(1200);
    });
});

describe('PhoneDisplays when the Mac app goes', () => {
    function bridgeWithLife() {
        const b = fakeBridge() as ReturnType<typeof fakeBridge> & { goneFn?: () => void; backFn?: () => void };
        b.onVirtualDisplays = (gone, back) => {
            b.goneFn = gone;
            b.backFn = back;
            return () => undefined;
        };
        return b;
    }

    it('tells the holder at once, forgets the display, and asks again once the app is back', async () => {
        const b = bridgeWithLife();
        const d = new PhoneDisplays(b);
        const holder = { lost: vi.fn(), regain: vi.fn() };
        await d.show('a', holder, 669, 707);
        expect(d.isPhoneDisplay(7)).toBe(true);
        // The native app crashed (Alma 0.4.1325, 2026-11-30 17:08:24).
        (b as { virtualDisplays: boolean }).virtualDisplays = false;
        b.goneFn!();
        await d.hide('nobody'); // the queue has run
        expect(holder.lost).toHaveBeenCalledWith(PHONE_DISPLAY_GONE);
        expect(d.current).toBeNull();
        expect(d.isPhoneDisplay(7)).toBe(false);
        // No removal is sent to an app that is gone.
        expect(b.calls).toEqual(['a 669x707']);
        (b as { virtualDisplays: boolean }).virtualDisplays = true;
        b.backFn!();
        expect(holder.regain).toHaveBeenCalledOnce();
        // Only once.
        b.backFn!();
        expect(holder.regain).toHaveBeenCalledOnce();
    });

    it('a phone that asked while the app was away is asked again once it is back', async () => {
        const b = bridgeWithLife();
        (b as { virtualDisplays: boolean }).virtualDisplays = false;
        const d = new PhoneDisplays(b);
        const holder = { lost: vi.fn(), regain: vi.fn() };
        await expect(d.show('a', holder, 669, 494)).rejects.toThrow(/unsupported/);
        (b as { virtualDisplays: boolean }).virtualDisplays = true;
        b.backFn!();
        expect(holder.regain).toHaveBeenCalledOnce();
    });

    it('a phone that turned it off, or left, is not asked again', async () => {
        const b = bridgeWithLife();
        const d = new PhoneDisplays(b);
        const holder = { lost: vi.fn(), regain: vi.fn() };
        await d.show('a', holder, 669, 707);
        b.goneFn!();
        await d.hide('a');
        b.backFn!();
        expect(holder.regain).not.toHaveBeenCalled();
    });
});

describe('parsePhoneSize', () => {
    it('takes a phone-sized {w, h} in points', () => {
        expect(parsePhoneSize({ w: 393.4, h: 852 })).toEqual({ w: 393, h: 852 });
        expect(parsePhoneSize(undefined)).toBeNull();
        expect(parsePhoneSize({ w: 10, h: 852 })).toBeNull();
        expect(parsePhoneSize({ w: 393, h: 9000 })).toBeNull();
        expect(parsePhoneSize({ w: '393', h: 852 })).toBeNull();
        expect(parsePhoneSize({ w: Number.NaN, h: 852 })).toBeNull();
    });
});

describe('PhoneDisplayReclaim', () => {
    it('asks for the display back on the first tap after another phone took it, and holds input until it is back', () => {
        const r = new PhoneDisplayReclaim();
        expect(r.onInput(true, 0)).toBe('pass');
        r.lost(PHONE_DISPLAY_TAKEN);
        expect(r.onInput(false, 1000)).toBe('pass'); // a pointer move alone
        expect(r.onInput(true, 1000)).toBe('ask');
        expect(r.onInput(true, 1500)).toBe('hold');
        expect(r.onInput(false, 1600)).toBe('hold');
        r.reset(); // shown again
        expect(r.onInput(true, 1700)).toBe('pass');
        expect(r.onInput(true, 9000)).toBe('pass');
    });

    it('asks again only after a pause when the ask went nowhere', () => {
        const r = new PhoneDisplayReclaim();
        r.lost(PHONE_DISPLAY_TAKEN);
        expect(r.onInput(true, 0)).toBe('ask');
        expect(r.onInput(true, PHONE_RECLAIM_GAP_MS - 1)).toBe('hold');
        expect(r.onInput(true, PHONE_RECLAIM_GAP_MS)).toBe('ask');
    });

    it('does not ask for a display the Mac app took away with it', () => {
        const r = new PhoneDisplayReclaim();
        r.lost(PHONE_DISPLAY_GONE);
        expect(r.onInput(true, 0)).toBe('pass');
    });
});

// Discord: 思维怪怪 — timeout cleanup and dirty wildcard teardown prevent ghost virtual displays.
describe('PhoneDisplays timeout and wildcard teardown', () => {
    it('sends compensating 0x0 removal when show times out', async () => {
        const b = fakeBridge('the virtual display did not come up in time');
        const d = new PhoneDisplays(b);
        await expect(d.show('s1', { lost() {} }, 1800, 1200)).rejects.toThrow(/did not come up in time/);
        expect(b.calls).toEqual(['s1 1800x1200', 's1 0x0']);
    });

    it('sends wildcard removal on hideAll when a handover fails with no active owner', async () => {
        const b = fakeBridge();
        const d = new PhoneDisplays(b);
        await d.show('s1', { lost() {} }, 1800, 1200);
        b.fail = 'reshape rejected';
        await expect(d.show('s2', { lost() {} }, 1200, 1800)).rejects.toThrow('reshape rejected');
        await d.hideAll();
        expect(b.calls).toEqual(['s1 1800x1200', 's2 1200x1800', '* 0x0']);
    });
});
