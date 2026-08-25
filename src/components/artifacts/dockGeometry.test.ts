import { describe, expect, it } from 'vitest';
import { FOCUS_COMPOSER_MAX_WIDTH, focusComposerBox, focusComposerLeftEdge, resolveDockWidth } from './dockGeometry';

describe('resolveDockWidth', () => {
    it('focus mode claims the entire content area, ignoring the saved width', () => {
        expect(resolveDockWidth({ isFocusMode: true, width: 480, availableWidth: 1600 })).toBe(1600);
    });

    it('normal mode honours the saved width', () => {
        expect(resolveDockWidth({ isFocusMode: false, width: 480, availableWidth: 1600 })).toBe(480);
    });

    it('never exceeds the available area, focus or not', () => {
        expect(resolveDockWidth({ isFocusMode: false, width: 9999, availableWidth: 800 })).toBe(800);
        expect(resolveDockWidth({ isFocusMode: true, width: 9999, availableWidth: 800 })).toBe(800);
    });
});

describe('focusComposerLeftEdge', () => {
    it('clears the main sidebar when it is open', () => {
        expect(focusComposerLeftEdge(false, 260)).toBe(276);
    });

    it('hugs the window edge when the sidebar is collapsed', () => {
        expect(focusComposerLeftEdge(true, 260)).toBe(16);
    });
});

describe('focusComposerBox', () => {
    it('centres over the preview area, not the window', () => {
        // 1600 window, 260 sidebar → area is 260..1600, centre 930
        expect(focusComposerBox(1600, false, 260, false).centerX).toBe(930);
    });

    it('centres over the window when the sidebar is collapsed', () => {
        expect(focusComposerBox(1600, true, 260, false).centerX).toBe(800);
    });

    it('never spans the preview: expanded stays a fraction of the area and is capped', () => {
        const wide = focusComposerBox(3000, false, 260, false);
        expect(wide.width).toBe(FOCUS_COMPOSER_MAX_WIDTH);
        const normal = focusComposerBox(1600, false, 260, false);
        expect(normal.width).toBeLessThan(1600 - 260);
    });

    it('collapsed is a small pill, always narrower than expanded', () => {
        const area = { w: 1600, collapsed: 260 };
        const pill = focusComposerBox(area.w, false, area.collapsed, true);
        const open = focusComposerBox(area.w, false, area.collapsed, false);
        expect(pill.width).toBeLessThan(open.width);
        expect(pill.width).toBeLessThanOrEqual(360);
    });

    it('stays usable in a cramped window', () => {
        const tiny = focusComposerBox(700, false, 260, false);
        expect(tiny.width).toBeGreaterThanOrEqual(320);
    });
});
