import { describe, expect, it } from 'vitest';
import { richMessageText, withRichText } from './telegram-rich-text';

// Rich messages (Bot API 10.1) carry their words in rich_message only; the
// bot used to log them as "[media]" (X: @Orz_C).
describe('telegram rich messages', () => {
    it('reads a paragraph of formatted rich texts', () => {
        const rich = {
            blocks: [
                {
                    type: 'paragraph',
                    text: [
                        '今天的',
                        { type: 'bold', text: '重点' },
                        '：',
                        { type: 'url', text: 'https://t.me/alma_test', url: 'https://t.me/alma_test' },
                        ' ',
                        { type: 'mention', text: '@someone', username: 'someone' },
                        ' ',
                        { type: 'custom_emoji', custom_emoji_id: '5368324170671202286', alternative_text: '😀' },
                    ],
                },
            ],
        };
        expect(richMessageText(rich)).toBe('今天的重点：https://t.me/alma_test @someone 😀');
    });

    it('reads headings, lists, quotes, tables, details and media captions', () => {
        const rich = {
            blocks: [
                { type: 'heading', text: { type: 'italic', text: '周报' }, size: 2 },
                {
                    type: 'list',
                    items: [
                        { label: '1.', blocks: [{ type: 'paragraph', text: '完成 A' }] },
                        { label: '2.', has_checkbox: true, is_checked: true, blocks: [{ type: 'paragraph', text: ['开始 ', { type: 'code', text: 'B' }] }] },
                    ],
                },
                { type: 'divider' },
                { type: 'blockquote', blocks: [{ type: 'paragraph', text: '引用' }], credit: 'Bob' },
                { type: 'table', cells: [[{ text: '名称', is_header: true }, { text: '数量' }], [{ text: '苹果' }, { text: '3' }]] },
                { type: 'details', summary: '更多', blocks: [{ type: 'pre', text: 'x = 1', language: 'py' }] },
                { type: 'photo', photo: [{ file_id: 'p', file_unique_id: 'u', width: 1, height: 1 }], caption: { text: ['夕阳 ', { type: 'hashtag', text: '#sunset' }] } },
                { type: 'document', document: { file_id: 'd', file_unique_id: 'v', file_name: 'notes.pdf' } },
                { type: 'mathematical_expression', expression: 'E=mc^2' },
            ],
        };
        expect(richMessageText(rich)).toBe(
            ['周报', '1. 完成 A', '2. [x] 开始 B', '> 引用 — Bob', '名称 | 数量', '苹果 | 3', '更多', 'x = 1', '[photo] 夕阳 #sunset', '[file: notes.pdf]', 'E=mc^2'].join('\n'),
        );
    });

    it('gives a rich message and the rich message it replies to a text; text and caption win', () => {
        const msg: Record<string, unknown> = {
            message_id: 22,
            chat: { id: -1001234, type: 'supergroup' },
            from: { id: 8, first_name: 'Amy' },
            reply_to_message: { message_id: 19, rich_message: { blocks: [{ type: 'paragraph', text: '原来的富文本消息' }] } },
            rich_message: { blocks: [{ type: 'paragraph', text: [{ type: 'mention', text: '@AlmaBot', username: 'AlmaBot' }, ' 帮我看看这个'] }] },
        };
        withRichText(msg);
        expect(msg.text).toBe('@AlmaBot 帮我看看这个');
        expect((msg.reply_to_message as Record<string, unknown>).text).toBe('原来的富文本消息');

        const plain = { text: '原文', rich_message: { blocks: [{ type: 'paragraph', text: '别的' }] } };
        withRichText(plain);
        expect(plain.text).toBe('原文');
        const captioned: Record<string, unknown> = { caption: '图注', photo: [] };
        withRichText(captioned);
        expect(captioned.text).toBeUndefined();
        const bare: Record<string, unknown> = { photo: [] };
        withRichText(bare);
        expect(bare.text).toBeUndefined();
    });
});
