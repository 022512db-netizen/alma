import { describe, expect, it } from 'vitest';
import type { HerdrCoreHold } from './core-client';
import { ParkedHolds } from './hold-park';

function fakeHold(): HerdrCoreHold & { closed: number; sizes: [number, number][]; end(): void } {
    let over = false;
    const h = {
        closed: 0,
        sizes: [] as [number, number][],
        resize(cols: number, rows: number) {
            h.sizes.push([cols, rows]);
        },
        close() {
            h.closed += 1;
            over = true;
        },
        end() {
            over = true;
        },
        get ended() {
            return over;
        },
    };
    return h;
}

describe('ParkedHolds', () => {
    it('keeps a closed view’s hold until the next view of the pane takes it', () => {
        const parked = new ParkedHolds();
        const hold = fakeHold();
        parked.park('p1', hold);
        expect(hold.closed).toBe(0);
        expect(parked.take('p2')).toBeNull();
        expect(parked.take('p1')).toBe(hold);
        expect(parked.take('p1')).toBeNull();
        expect(hold.closed).toBe(0);
    });

    it('lets go of the older hold when a second view of the pane closes', () => {
        const parked = new ParkedHolds();
        const a = fakeHold();
        const b = fakeHold();
        parked.park('p1', a);
        parked.park('p1', b);
        expect(a.closed).toBe(1);
        expect(b.closed).toBe(0);
        expect(parked.take('p1')).toBe(b);
    });

    it('drops a hold whose terminal ended', () => {
        const parked = new ParkedHolds();
        const hold = fakeHold();
        parked.park('p1', hold);
        hold.end();
        expect(parked.take('p1')).toBeNull();
        const gone = fakeHold();
        gone.end();
        parked.park('p2', gone);
        expect(parked.size).toBe(0);
    });

    it('lets go of the oldest past its limit', () => {
        const parked = new ParkedHolds(2);
        const holds = [fakeHold(), fakeHold(), fakeHold()];
        holds.forEach((h, i) => parked.park(`p${i}`, h));
        expect(holds.map(h => h.closed)).toEqual([1, 0, 0]);
        expect(parked.size).toBe(2);
        expect(parked.take('p0')).toBeNull();
    });
});
