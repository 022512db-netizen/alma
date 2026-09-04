import { describe, expect, it } from 'vitest';
import { resolvePromptCaretPosition, shouldSnapPromptCaret } from './prompt-caret';

describe('prompt caret positioning', () => {
    it('accounts for the textarea scroll offset on both axes', () => {
        expect(
            resolvePromptCaretPosition({
                textarea: { left: 100, top: 200 },
                wrapper: { left: 80, top: 170 },
                mirror: { left: -10_000, top: 0 },
                measuredCaret: { left: -9_940, top: 144 },
                scrollLeft: 12,
                scrollTop: 96,
            })
        ).toEqual({ left: 68, top: 78 });
    });

    it('animates movement within the same line', () => {
        expect(shouldSnapPromptCaret({ left: 24, top: 36 }, { left: 32, top: 36 })).toBe(false);
    });

    it('snaps when the caret moves to another line', () => {
        expect(shouldSnapPromptCaret({ left: 80, top: 36 }, { left: 12, top: 56 })).toBe(true);
    });

    it('snaps when a long textarea scrolls vertically', () => {
        expect(shouldSnapPromptCaret({ left: 32, top: 180 }, { left: 40, top: 179 })).toBe(true);
    });
});
