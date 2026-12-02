import { describe, expect, it } from 'vitest';
import { imagePromptOf } from './image-prompt';

describe('imagePromptOf', () => {
    it("draws from the user's words, without the notes the chat view puts before them", () => {
        expect(
            imagePromptOf([
                { type: 'text', text: '[This message arrived while you were busy with another turn. It was not part of that turn …]' },
                { type: 'text', text: '[Message sent-at: 2026-12-02 14:45:52 Wed (Asia/Shanghai, UTC+08:00) (= 2026-12-02T06:45:52.000Z); message time is not event/due/completion time.]' },
                { type: 'text', text: '画一只在月光下的屋顶上打盹的橘猫，水彩风格' },
                { type: 'file', text: undefined },
            ])
        ).toBe('画一只在月光下的屋顶上打盹的橘猫，水彩风格');
    });

    it('keeps every text part of the message itself, and is empty with none', () => {
        expect(imagePromptOf([{ type: 'text', text: 'a cat' }, { type: 'text', text: 'on a roof' }])).toBe('a cat\non a roof');
        expect(imagePromptOf([{ type: 'text', text: '[Message sent-at: x]' }])).toBe('');
        expect(imagePromptOf(undefined)).toBe('');
    });
});
