import { describe, expect, it } from 'vitest';
import { focusComposerLeftEdge, resolveDockWidth } from './dockGeometry';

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
