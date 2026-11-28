import { describe, expect, it, vi } from 'vitest';
import type { VirtualDisplayInfo } from './iab-rtc-bridge';
import { parsePhoneSize, PhoneDisplays, type PhoneDisplayBridge } from './screen-phone-display';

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
