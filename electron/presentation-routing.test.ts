import { describe, expect, it } from 'vitest';
import { shouldEnablePresentationSkill } from './presentation-routing';

describe('shouldEnablePresentationSkill', () => {
    it.each([
        '帮我生成一份 PPT',
        'Create a presentation for the board',
        'Please redesign this slide deck',
        '根据这些数据制作路演材料',
        '优化 quarterly-review.pptx',
        '给孩子做个数学课件',
    ])('routes presentation request: %s', text => {
        expect(shouldEnablePresentationSkill(text)).toBe(true);
    });

    it('routes file-only PPTX attachments', () => {
        expect(
            shouldEnablePresentationSkill('', [
                { type: 'file', filename: 'board-review.pptx', mediaType: 'application/vnd.openxmlformats-officedocument.presentationml.presentation' },
            ])
        ).toBe(true);
    });

    it.each(['修复网页里的 slider', '写一份季度报告', '总结这篇文章', 'make the sidebar narrower'])('does not over-route: %s', text => {
        expect(shouldEnablePresentationSkill(text)).toBe(false);
    });
});
