import { describe, expect, it } from 'vitest';
import { __test } from './cjkStrongFallback';

const text = (value: string) => ({ type: 'text', value });

describe('remarkCjkStrong', () => {
    it('re-emphasizes a leftover run that CJK punctuation blocked', () => {
        const tree = { type: 'root', children: [{ type: 'paragraph', children: [text('**对话、引用（@）**怎么用')] }] };
        __test.walk(tree);
        expect(tree.children[0].children).toEqual([{ type: 'strong', children: [text('对话、引用（@）')] }, text('怎么用')]);
    });

    it('leaves text without markers untouched', () => {
        const tree = { type: 'root', children: [{ type: 'paragraph', children: [text('plain 2 * 3 * 4')] }] };
        __test.walk(tree);
        expect(tree.children[0].children).toEqual([text('plain 2 * 3 * 4')]);
    });

    it('never reaches into code (already its own node type)', () => {
        const tree = { type: 'root', children: [{ type: 'paragraph', children: [{ type: 'inlineCode', value: '**not bold**' }] }] };
        __test.walk(tree);
        expect(tree.children[0].children).toEqual([{ type: 'inlineCode', value: '**not bold**' }]);
    });

    it('ignores whitespace-hugging or empty runs', () => {
        const tree = { type: 'root', children: [{ type: 'paragraph', children: [text('a ** b ** c ****')] }] };
        __test.walk(tree);
        expect(tree.children[0].children).toEqual([text('a ** b ** c ****')]);
    });
});
