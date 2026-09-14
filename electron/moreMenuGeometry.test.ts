import { describe, expect, it } from 'vitest';
import { menuTriggerToScreen, menuSizeToScreen, menuHorizontalPosition } from './moreMenuGeometry';

describe('detached menu CSS/DIP geometry', () => {
    it.each([0.5, 0.8, 1, 1.25, 2])('converts trigger coordinates at zoom %s', zoom => {
        const origin = { x: -1920, y: 120 };
        const rect = { x: 40, y: 1000, width: 24, height: 24 };
        expect(menuTriggerToScreen(rect, origin, zoom)).toEqual({
            x: -1920 + 40 * zoom,
            y: 120 + 1000 * zoom,
            width: Math.round(24 * zoom),
            height: Math.round(24 * zoom),
        });
        expect(menuSizeToScreen(280, 440, zoom)).toEqual({ width: 280 * zoom, height: 440 * zoom });
    });
    it('rounds native geometry and never applies the display device scale', () => {
        expect(menuTriggerToScreen({ x: 1.2, y: 2.8, width: 23.6, height: 25.4 }, { x: 10, y: 20 }, 1)).toEqual({ x: 11, y: 23, width: 24, height: 25 });
        expect(menuSizeToScreen(200.1, 300.1, 1.25)).toEqual({ width: 251, height: 376 });
    });
    it('recomputes cached CSS size using the current popup zoom', () => {
        expect(menuSizeToScreen(280, 440, 1)).toEqual({ width: 280, height: 440 });
        expect(menuSizeToScreen(280, 440, 0.8)).toEqual({ width: 224, height: 352 });
    });
    it.each([0.8, 1, 1.25, 2])('keeps the visible bubble inside the owner at zoom %s', zoom => {
        const workArea = { x: -1920, y: 0, width: 1920, height: 1080 };
        const owner = { x: -1600, y: 100, width: 1200, height: 900 };
        const width = 280 * zoom;
        const x = menuHorizontalPosition(owner.x + 27 * zoom, width, workArea, owner, zoom);
        expect(x + 16 * zoom).toBeGreaterThanOrEqual(owner.x + 4);
        expect(x + width - 16 * zoom).toBeLessThanOrEqual(owner.x + owner.width - 4);
    });
    it('keeps an off-screen owner constrained to the display', () => {
        expect(menuHorizontalPosition(-20, 280, { x: 0, y: 0, width: 1200, height: 900 }, { x: -100, y: 0, width: 1000, height: 900 }, 1)).toBe(4);
    });
});
