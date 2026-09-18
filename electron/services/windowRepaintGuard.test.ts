import { describe, expect, it } from 'vitest';
import { BlankFrameLadder, PROBE_PATCH_SIZE, isBlankBitmap, probeRects } from './windowRepaintGuard';

function bitmap(width: number, height: number, alphaAt?: (x: number, y: number) => number): Uint8Array {
    const out = new Uint8Array(width * height * 4);
    for (let y = 0; y < height; y++) {
        for (let x = 0; x < width; x++) {
            out[(y * width + x) * 4 + 3] = alphaAt ? alphaAt(x, y) : 0;
        }
    }
    return out;
}

describe('isBlankBitmap', () => {
    it('is blank when every alpha byte is zero', () => {
        expect(isBlankBitmap(bitmap(16, 16), 16, 16)).toBe(true);
    });

    it('is painted when any sampled pixel has alpha, including a faint vibrancy background', () => {
        expect(
            isBlankBitmap(
                bitmap(16, 16, () => 1),
                16,
                16
            )
        ).toBe(false);
        expect(
            isBlankBitmap(
                bitmap(16, 16, () => 255),
                16,
                16
            )
        ).toBe(false);
    });

    it('samples on a grid at high DPI (retina 2x patch is 32x32)', () => {
        // Only the middle row is painted: the sampling step must still hit it.
        const painted = bitmap(32, 32, (_x, y) => (y === 16 ? 200 : 0));
        expect(isBlankBitmap(painted, 32, 32)).toBe(false);
    });

    it('treats a truncated or empty buffer as blank', () => {
        expect(isBlankBitmap(new Uint8Array(0), 16, 16)).toBe(true);
        expect(isBlankBitmap(new Uint8Array(10), 0, 0)).toBe(true);
    });
});

describe('probeRects', () => {
    it('places three patches away from the rounded corners', () => {
        const rects = probeRects({ width: 1200, height: 800 });
        expect(rects).toHaveLength(3);
        for (const r of rects) {
            expect(r.width).toBe(PROBE_PATCH_SIZE);
            expect(r.x).toBeGreaterThan(40);
            expect(r.x + r.width).toBeLessThan(1200 - 40);
            expect(r.y).toBeGreaterThanOrEqual(40);
            expect(r.y + r.height).toBeLessThanOrEqual(800 - 40);
        }
        expect(rects[1].y).toBe(400 - PROBE_PATCH_SIZE / 2);
    });

    it('declines a window too small to probe safely', () => {
        expect(probeRects({ width: 80, height: 60 })).toEqual([]);
    });
});

describe('BlankFrameLadder', () => {
    it('ignores a single blank frame and acts on the second', () => {
        const ladder = new BlankFrameLadder();
        expect(ladder.record('blank', true)).toBeNull();
        expect(ladder.recovering).toBe(false);
        expect(ladder.record('blank', true)).toBe('invalidate');
        expect(ladder.recovering).toBe(true);
    });

    it('climbs invalidate → nudge → reload, then only reports', () => {
        let t = 0;
        const ladder = new BlankFrameLadder({ now: () => t, maxReloads: 2, reloadCooldownMs: 60_000 });
        ladder.record('blank', true);
        expect(ladder.record('blank', true)).toBe('invalidate');
        expect(ladder.record('blank', true)).toBe('nudge');
        expect(ladder.record('blank', true)).toBe('reload');
        // The reload replaces the document; the ladder starts over.
        ladder.documentReplaced();
        ladder.record('blank', true);
        expect(ladder.record('blank', true)).toBe('invalidate');
        expect(ladder.record('blank', true)).toBe('nudge');
        // Second reload inside the cooldown window is refused.
        expect(ladder.record('blank', true)).toBe('report');
        t = 61_000;
        expect(ladder.record('blank', true)).toBe('reload');
        ladder.documentReplaced();
        // Lifetime cap reached: never a third reload.
        t = 200_000;
        ladder.record('blank', true);
        ladder.record('blank', true);
        ladder.record('blank', true);
        expect(ladder.record('blank', true)).toBe('report');
        expect(ladder.record('blank', true)).toBe('report');
    });

    it('never reloads a renderer whose heartbeat is gone', () => {
        const ladder = new BlankFrameLadder();
        ladder.record('blank', false);
        ladder.record('blank', false);
        ladder.record('blank', false);
        expect(ladder.record('blank', false)).toBe('report');
        // Once the renderer is back, the reload is available.
        expect(ladder.record('blank', true)).toBe('reload');
    });

    it('resets on a painted frame and ignores skipped probes', () => {
        const ladder = new BlankFrameLadder();
        ladder.record('blank', true);
        expect(ladder.record('skipped', true)).toBeNull();
        expect(ladder.blankStreak).toBe(1);
        expect(ladder.record('painted', true)).toBeNull();
        expect(ladder.blankStreak).toBe(0);
        expect(ladder.recovering).toBe(false);
        expect(ladder.record('blank', true)).toBeNull();
    });

    it('counts three capture timeouts as one blank probe', () => {
        const ladder = new BlankFrameLadder();
        expect(ladder.record('timeout', true)).toBeNull();
        expect(ladder.record('timeout', true)).toBeNull();
        expect(ladder.record('timeout', true)).toBeNull();
        expect(ladder.blankStreak).toBe(1);
        expect(ladder.record('blank', true)).toBe('invalidate');
    });
});
