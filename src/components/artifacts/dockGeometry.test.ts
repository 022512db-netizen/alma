import { describe, expect, it } from 'vitest';
import {
    dockManualMaxWidth,
    COMFORT_CHAT_COLUMN_WIDTH,
    windowWidthForDockOpen,
    FOCUS_COMPOSER_MAX_WIDTH,
    focusComposerBox,
    focusComposerLeftEdge,
    resolveDockWidth,
    focusComposerRevealed,
    focusComposerHiddenOffset,
    focusComposerTuckTranslate,
    focusComposerAwayTranslate,
    FOCUS_COMPOSER_PEEK_PX,
    focusHandleRevealed,
    pointerInRevealZone,
    FOCUS_REVEAL_BAND_PX,
    FOCUS_REVEAL_SIDE_PAD_PX,
    FOCUS_COMPOSER_BOTTOM_PX,
    FOCUS_HANDLE_DROP_PX,
} from './dockGeometry';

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

describe('focusComposerRevealed', () => {
    const base = { pointerNearBottom: false, composerFocused: false, userHidden: false };

    it('is simply there — proximity is not a condition of existing', () => {
        expect(focusComposerRevealed(base)).toBe(true);
        expect(focusComposerRevealed({ ...base, pointerNearBottom: true })).toBe(true);
    });

    it('goes away only when the user tucks it', () => {
        expect(focusComposerRevealed({ ...base, userHidden: true })).toBe(false);
    });

    it('stays tucked when the pointer merely passes by — the tab sits on the edge', () => {
        expect(focusComposerRevealed({ ...base, userHidden: true, pointerNearBottom: true })).toBe(false);
    });

    it('comes back for real engagement, not for proximity', () => {
        expect(focusComposerRevealed({ ...base, userHidden: true, composerFocused: true })).toBe(true);
    });
});

describe('focusHandleRevealed', () => {
    it('stays behind the composer until someone comes near', () => {
        expect(focusHandleRevealed({ pointerNearBottom: false, composerFocused: false })).toBe(false);
        expect(focusHandleRevealed({ pointerNearBottom: true, composerFocused: false })).toBe(true);
    });

    it('stays out while the composer is engaged', () => {
        expect(focusHandleRevealed({ pointerNearBottom: false, composerFocused: true })).toBe(true);
    });
});

describe('focusComposerHiddenOffset', () => {
    it('leaves a tab behind rather than sliding fully off', () => {
        expect(focusComposerHiddenOffset(120)).toBe(120 - FOCUS_COMPOSER_PEEK_PX);
    });

    it('never pushes upward on a composer smaller than the peek', () => {
        expect(focusComposerHiddenOffset(10)).toBe(0);
        expect(focusComposerHiddenOffset(0)).toBe(0);
        expect(focusComposerHiddenOffset(Number.NaN)).toBe(0);
    });
});

describe('focus-mode bottom inset', () => {
    it('leaves the handle room to slide out inside the window', () => {
        expect(FOCUS_COMPOSER_BOTTOM_PX).toBeGreaterThan(FOCUS_HANDLE_DROP_PX);
    });
});

describe('focusComposerTuckTranslate', () => {
    it('carries the tab past the floating gap so the window edge clips it', () => {
        const height = 48;
        const travel = focusComposerTuckTranslate(height);
        // What remains visible is exactly the peek, measured from the window edge.
        expect(FOCUS_COMPOSER_BOTTOM_PX - travel + height).toBe(FOCUS_COMPOSER_PEEK_PX);
    });

    it('never leaves the tab hovering above the edge', () => {
        expect(focusComposerTuckTranslate(200)).toBeGreaterThan(FOCUS_COMPOSER_BOTTOM_PX);
    });
});

describe('focusComposerAwayTranslate', () => {
    it('takes the tab off the page entirely when nobody is reaching for it', () => {
        const height = 48;
        const away = focusComposerAwayTranslate(height);
        // Its top edge ends up below the window's bottom edge.
        expect(FOCUS_COMPOSER_BOTTOM_PX - away + height).toBeLessThan(0);
    });

    it('always travels further than the peeking tuck', () => {
        expect(focusComposerAwayTranslate(48)).toBeGreaterThan(focusComposerTuckTranslate(48));
    });
});

describe('pointerInRevealZone', () => {
    const zone = { viewportHeight: 900, centerX: 700, width: 400 };

    it('ignores the pointer above the band, however well centred', () => {
        expect(pointerInRevealZone({ ...zone, x: 700, y: 900 - FOCUS_REVEAL_BAND_PX - 1 })).toBe(false);
        expect(pointerInRevealZone({ ...zone, x: 700, y: 900 - FOCUS_REVEAL_BAND_PX })).toBe(true);
    });

    it('ignores the far corners — the bottom edge is not one big trigger', () => {
        expect(pointerInRevealZone({ ...zone, x: 10, y: 899 })).toBe(false);
        expect(pointerInRevealZone({ ...zone, x: 1400, y: 899 })).toBe(false);
    });

    it('reaches a little past the composer edges, so approaching counts', () => {
        const edge = 700 + 200;
        expect(pointerInRevealZone({ ...zone, x: edge + FOCUS_REVEAL_SIDE_PAD_PX, y: 899 })).toBe(true);
        expect(pointerInRevealZone({ ...zone, x: edge + FOCUS_REVEAL_SIDE_PAD_PX + 1, y: 899 })).toBe(false);
    });

    it('is symmetric about the composer', () => {
        expect(pointerInRevealZone({ ...zone, x: 700 - 250, y: 899 })).toBe(pointerInRevealZone({ ...zone, x: 700 + 250, y: 899 }));
    });
});

describe('dockManualMaxWidth', () => {
    it('always leaves the chat column standing next to an expanded sidebar', () => {
        expect(dockManualMaxWidth({ windowWidth: 1600, sidebarCollapsed: false, mainSidebarWidth: 300, panelWidth: 0 })).toBe(1600 - 300 - 360);
    });

    it('reserves the floating chrome when the sidebar is collapsed', () => {
        expect(dockManualMaxWidth({ windowWidth: 1600, sidebarCollapsed: true, mainSidebarWidth: 300, panelWidth: 0 })).toBe(1600 - 190 - 360);
    });

    it('subtracts the legacy artifact panel', () => {
        expect(dockManualMaxWidth({ windowWidth: 1600, sidebarCollapsed: false, mainSidebarWidth: 300, panelWidth: 400 })).toBe(1600 - 300 - 360 - 400);
    });

    it('never collapses below a usable dock on tiny windows', () => {
        expect(dockManualMaxWidth({ windowWidth: 500, sidebarCollapsed: false, mainSidebarWidth: 300, panelWidth: 0 })).toBe(300);
    });

    it('resolveDockWidth clamps manual sizing to the ceiling but focus ignores it', () => {
        expect(resolveDockWidth({ isFocusMode: false, width: 9999, availableWidth: 1600, manualMaxWidth: 940 })).toBe(940);
        expect(resolveDockWidth({ isFocusMode: true, width: 400, availableWidth: 1600, manualMaxWidth: 940 })).toBe(1600);
    });
});

describe('windowWidthForDockOpen', () => {
    it('reserves sidebar + a comfortable chat column + the chosen dock width', () => {
        expect(windowWidthForDockOpen({ sidebarOccupied: 260, dockWidth: 420, dockMinWidth: 300, panelWidth: 0 })).toBe(260 + COMFORT_CHAT_COLUMN_WIDTH + 420);
    });

    it('never plans for a dock narrower than it renders', () => {
        expect(windowWidthForDockOpen({ sidebarOccupied: 260, dockWidth: 120, dockMinWidth: 300, panelWidth: 0 })).toBe(260 + COMFORT_CHAT_COLUMN_WIDTH + 300);
    });

    it('counts the legacy panel and keeps room for collapsed chrome', () => {
        expect(windowWidthForDockOpen({ sidebarOccupied: 0, dockWidth: 420, dockMinWidth: 300, panelWidth: 200 })).toBeGreaterThan(
            COMFORT_CHAT_COLUMN_WIDTH + 420 + 200
        );
    });
});
