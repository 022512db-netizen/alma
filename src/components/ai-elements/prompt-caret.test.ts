import { describe, expect, it } from 'vitest';
import {
    getPromptCaretMirrorWidth,
    isPromptCaretNavigationKey,
    MAX_PREDICTED_CARET_CHARS,
    PROMPT_CARET_MIRROR_TYPOGRAPHY,
    promptLineCountChanged,
    resolvePromptCaretPosition,
    shouldSnapPromptCaret,
} from './prompt-caret';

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

    it('snaps same-line keyboard moves so a held arrow key never leaves the caret behind', () => {
        expect(shouldSnapPromptCaret({ left: 24, top: 36 }, { left: 16, top: 36 }, true)).toBe(true);
        for (const key of ['ArrowLeft', 'ArrowRight', 'ArrowUp', 'ArrowDown', 'Home', 'End', 'Backspace', 'Delete']) {
            expect(isPromptCaretNavigationKey(key)).toBe(true);
        }
        expect(isPromptCaretNavigationKey('a')).toBe(false);
    });

    it('skips the optimistic nudge when a newline is removed, not only when one is added', () => {
        expect(promptLineCountChanged('中文「第一行\n」', '中文「第一行」')).toBe(true);
        expect(promptLineCountChanged('中文「第一行」', '中文「第一行\n」')).toBe(true);
        expect(promptLineCountChanged('abc', 'abcd')).toBe(false);
    });

    it('mirrors the properties that decide CJK line breaking', () => {
        expect(PROMPT_CARET_MIRROR_TYPOGRAPHY).toContain('line-break');
        expect(PROMPT_CARET_MIRROR_TYPOGRAPHY).toContain('word-break');
        expect(PROMPT_CARET_MIRROR_TYPOGRAPHY).toContain('unicode-bidi');
    });

    it('wraps the mirror at the exact fractional width, not the rounded clientWidth', () => {
        const box = (rect: number, offset: number, client: number) => ({
            offsetWidth: offset,
            clientWidth: client,
            getBoundingClientRect: () => ({ width: rect }) as DOMRect,
        });
        const noBorder = { borderLeftWidth: '0px', borderRightWidth: '0px' };
        // 150% display scaling: 523.33px textarea, clientWidth rounds to 523.
        expect(getPromptCaretMirrorWidth(box(523.33, 523, 523), noBorder)).toBeCloseTo(523.33);
        // A classic Windows scrollbar takes 17px out of the wrap width.
        expect(getPromptCaretMirrorWidth(box(523.33, 523, 506), noBorder)).toBeCloseTo(506.33);
        expect(getPromptCaretMirrorWidth(box(522, 522, 520), { borderLeftWidth: '1px', borderRightWidth: '1px' })).toBe(520);
        // A scaled ancestor skews the rect; fall back to the layout width.
        expect(getPromptCaretMirrorWidth(box(300, 500, 500), noBorder)).toBe(500);
    });

    it('does not guess the caret ahead for a pasted or dictated chunk', () => {
        expect(MAX_PREDICTED_CARET_CHARS).toBeLessThan(10);
    });
});
