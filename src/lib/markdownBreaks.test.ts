import { describe, expect, it } from 'vitest';
import { remarkTerminalBreaks } from './markdownBreaks';

type N = { type: string; value?: string; children?: N[] };
const run = (tree: N) => {
    remarkTerminalBreaks()(tree);
    return tree;
};
const text = (value: string): N => ({ type: 'text', value });

describe('remarkTerminalBreaks', () => {
    it('keeps the lines of a terminal paragraph apart (Discord: jplay0647)', () => {
        const tree = run({
            type: 'root',
            children: [{ type: 'paragraph', children: [{ type: 'strong', children: [text('Q5')] }, text(' 配置入口：\nA. 详情页\nB. 弹窗\nC. 两处都放。')] }],
        });
        expect(tree.children?.[0].children?.map(n => n.type + (n.value ? `:${n.value}` : ''))).toEqual([
            'strong',
            'text: 配置入口：',
            'break',
            'text:A. 详情页',
            'break',
            'text:B. 弹窗',
            'break',
            'text:C. 两处都放。',
        ]);
    });

    it('leaves code and inline code alone', () => {
        const tree = run({
            type: 'root',
            children: [
                { type: 'code', value: 'a\nb' },
                { type: 'paragraph', children: [{ type: 'inlineCode', value: 'x\ny' }] },
            ],
        });
        expect(tree.children?.[0]).toEqual({ type: 'code', value: 'a\nb' });
        expect(tree.children?.[1].children).toEqual([{ type: 'inlineCode', value: 'x\ny' }]);
    });

    it('does not leave empty text around a trailing newline', () => {
        const tree = run({ type: 'root', children: [{ type: 'paragraph', children: [text('a\n')] }] });
        expect(tree.children?.[0].children).toEqual([text('a'), { type: 'break' }]);
    });
});
