import type { ModelMessage } from 'ai';
import { describe, expect, it } from 'vitest';
import { replaceImagesWithUnsupportedNotice } from './visionImagePolicy';

describe('text-only model image fallback', () => {
    it('replaces image bytes with an explicit non-vision notice', () => {
        const messages: ModelMessage[] = [
            {
                role: 'user',
                content: [
                    { type: 'text', text: 'what is this?' },
                    { type: 'file', mediaType: 'image/png', filename: 'screen.png', data: 'data:image/png;base64,AAAA' },
                ],
            },
        ];

        const result = replaceImagesWithUnsupportedNotice(messages, 'glm-5.3', false);
        expect(result[0].content).toEqual([
            { type: 'text', text: 'what is this?' },
            {
                type: 'text',
                text: '[无法查看图片「screen.png」：当前模型 glm-5.3 不支持图片输入，且未配置视觉模型。请不要猜测图片内容。]',
            },
        ]);
        expect(JSON.stringify(result)).not.toContain('data:image/png');
    });

    it('names the saved file when the path note follows the image', () => {
        const note =
            '[Attachment saved: "screen.png" (image/png, 1 KB) from the user is at /a b/attachments/x/screen.png. Open it with Read when you can see images.]';
        const result = replaceImagesWithUnsupportedNotice(
            [
                {
                    role: 'user',
                    content: [
                        { type: 'file', mediaType: 'image/png', filename: 'screen.png', data: 'data:image/png;base64,AAAA' },
                        { type: 'text', text: note },
                    ],
                },
            ],
            'glm-5.3',
            false
        );
        const [notice, kept] = result[0].content as { text: string }[];
        expect(notice.text).toContain('图片文件已保存在 /a b/attachments/x/screen.png：');
        expect(kept.text).toBe(note);
    });
});
