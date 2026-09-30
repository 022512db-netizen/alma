import { describe, expect, it } from 'vitest';
import { joinReasoningParts } from './joinReasoningParts';

describe('joinReasoningParts', () => {
    it('glues a reasoning stream that a proxy split into one part per token', () => {
        expect(joinReasoningParts(['用户', '想要', '修复', '这个', 'bug。'])).toBe('用户想要修复这个bug。');
        expect(joinReasoningParts(['The', ' user', ' wants', ' a', ' fix.'])).toBe('The user wants a fix.');
    });

    it('keeps whole summary paragraphs apart', () => {
        const a = '**Inspecting the layout**\n\nI need to look at how the header cluster is positioned.';
        const b = '**Checking fonts**\n\nThe root font size is user-configurable, so rem sizes scale.';
        expect(joinReasoningParts([a, b])).toBe(`${a}\n\n${b}`);
        const c = 'First I will read the component and measure the rendered buttons carefully.';
        const d = 'Then I will compare the offsets at a larger font size to confirm the overflow.';
        expect(joinReasoningParts([c, d])).toBe(`${c}\n\n${d}`);
    });

    it('starts a paragraph for a short titled part and skips empty parts', () => {
        expect(joinReasoningParts(['Some longer thought that reads as its own paragraph.', '', '**Next**'])).toBe(
            'Some longer thought that reads as its own paragraph.\n\n**Next**'
        );
    });
});
