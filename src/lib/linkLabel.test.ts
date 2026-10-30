import { describe, expect, it } from 'vitest';
import { describeUrl, isBareUrlText, linkHost, splitLinks } from './linkLabel';

describe('linkHost', () => {
    it('returns the hostname without www for http(s) links', () => {
        expect(linkHost('https://www.github.com/yetone/alma')).toBe('github.com');
        expect(linkHost('http://localhost:5173/')).toBe('localhost');
    });
    it('rejects non-http schemes and junk', () => {
        expect(linkHost('alma://thread/abc')).toBeNull();
        expect(linkHost('mailto:a@b.c')).toBeNull();
        expect(linkHost('#section')).toBeNull();
        expect(linkHost('streamdown:incomplete-link')).toBeNull();
        expect(linkHost(undefined)).toBeNull();
    });
});

describe('isBareUrlText', () => {
    it('matches the href itself and its copy variants', () => {
        const href = 'https://www.example.com/docs/';
        expect(isBareUrlText('https://www.example.com/docs/', href)).toBe(true);
        expect(isBareUrlText('example.com/docs', href)).toBe(true);
        expect(isBareUrlText('http://example.com/docs', href)).toBe(true);
    });
    it('does not match descriptive text', () => {
        expect(isBareUrlText('模型说明', 'https://huggingface.co/x')).toBe(false);
        expect(isBareUrlText('', 'https://huggingface.co/x')).toBe(false);
    });
    it('treats percent-encoded and decoded forms as the same URL', () => {
        expect(isBareUrlText('https://zh.wikipedia.org/wiki/%E4%B8%AD%E6%96%87', 'https://zh.wikipedia.org/wiki/中文')).toBe(true);
    });
});

describe('describeUrl', () => {
    it('shows just the host for a root URL', () => {
        expect(describeUrl('https://www.anthropic.com/')).toBe('anthropic.com');
        expect(describeUrl('https://example.com/index.html')).toBe('example.com');
    });
    it('keeps short paths whole and drops query/fragment', () => {
        expect(describeUrl('https://github.com/yetone/alma?tab=readme#top')).toBe('github.com/yetone/alma');
    });
    it('decodes percent-encoded segments', () => {
        expect(describeUrl('https://zh.wikipedia.org/wiki/%E4%B8%AD%E6%96%87')).toBe('zh.wikipedia.org/wiki/中文');
    });
    it('folds the middle of a long path but keeps owner and page', () => {
        expect(describeUrl('https://github.com/huggingface/transformers/blob/main/docs/source/en/model_doc/qwen3.md')).toBe(
            'github.com/huggingface/…/qwen3.md'
        );
    });
    it('truncates an overlong last segment', () => {
        const label = describeUrl('https://huggingface.co/Qwen/Qwen3-Coder-480B-A35B-Instruct-FP8-Preview-Extra-Long-Name');
        expect(label.startsWith('huggingface.co/Qwen/')).toBe(true);
        expect(label.endsWith('…')).toBe(true);
        expect(label.length).toBeLessThanOrEqual(56);
    });
    it('returns the input untouched when it is not a URL', () => {
        expect(describeUrl('not a url')).toBe('not a url');
    });
});

describe('splitLinks', () => {
    it('cuts plain text into words and links', () => {
        expect(splitLinks('https://github.com/Guuuu233/claude-tui-boost 我觉得这个功能')).toEqual([
            { url: 'https://github.com/Guuuu233/claude-tui-boost' },
            { text: ' 我觉得这个功能' },
        ]);
    });
    it('keeps sentence punctuation and CJK text out of the link', () => {
        expect(splitLinks('see https://example.com/a.')).toEqual([{ text: 'see ' }, { url: 'https://example.com/a' }, { text: '.' }]);
        expect(splitLinks('看https://example.com/a，然后')).toEqual([{ text: '看' }, { url: 'https://example.com/a' }, { text: '，然后' }]);
        expect(splitLinks('(https://example.com/x)')).toEqual([{ text: '(' }, { url: 'https://example.com/x' }, { text: ')' }]);
        expect(splitLinks('https://en.wikipedia.org/wiki/Foo_(bar)')).toEqual([{ url: 'https://en.wikipedia.org/wiki/Foo_(bar)' }]);
    });
    it('leaves text without links whole', () => {
        expect(splitLinks('no links here')).toEqual([{ text: 'no links here' }]);
        expect(splitLinks('')).toEqual([]);
    });
});
