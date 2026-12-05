import { describe, it, expect } from 'vitest';
import { buildReplyTo, normalizeReplyTo, replyContextText, replyExcerpt, withNormalizedReplyTo, REPLY_EXCERPT_MAX } from './messageReply';

describe('replyExcerpt', () => {
    it('reads as one plain line without injected context or markdown furniture', () => {
        const text = '<quote>file.ts:1-3\nconst a = 1;</quote>\n\n# Title\n> quoted\n- item one\n\nsee @[Plan](alma://thread/abc)  now';
        expect(replyExcerpt(text)).toBe('Title quoted item one see @Plan now');
    });
    it('drops thinking and system reminders', () => {
        expect(replyExcerpt('<think>hmm</think>Answer <system-reminder>x</system-reminder>here')).toBe('Answer here');
    });
    it('clips long text with an ellipsis', () => {
        const out = replyExcerpt('a'.repeat(1000));
        expect(out.length).toBe(REPLY_EXCERPT_MAX);
        expect(out.endsWith('…')).toBe(true);
    });
});

describe('buildReplyTo', () => {
    it('snapshots the original message', () => {
        expect(buildReplyTo({ id: 'm1', threadId: 't1', role: 'assistant', text: 'Hello\n\nworld' })).toEqual({
            messageId: 'm1',
            threadId: 't1',
            role: 'assistant',
            excerpt: 'Hello world',
        });
    });
    it('refuses optimistic bubbles and non-chat roles', () => {
        expect(buildReplyTo({ id: 'optimistic-1', threadId: 't1', role: 'user', text: 'x' })).toBeNull();
        expect(buildReplyTo({ id: 'm1', threadId: 't1', role: 'system', text: 'x' })).toBeNull();
    });
});

describe('normalizeReplyTo', () => {
    it('accepts a well-formed value and re-cleans the excerpt', () => {
        expect(normalizeReplyTo({ messageId: ' m1 ', threadId: 't1', role: 'user', excerpt: '  a\n b ' })).toEqual({
            messageId: 'm1',
            threadId: 't1',
            role: 'user',
            excerpt: 'a b',
        });
    });
    it('rejects junk', () => {
        expect(normalizeReplyTo(null)).toBeUndefined();
        expect(normalizeReplyTo('m1')).toBeUndefined();
        expect(normalizeReplyTo({ threadId: 't1' })).toBeUndefined();
        expect(normalizeReplyTo({ messageId: 'x'.repeat(201), threadId: 't1' })).toBeUndefined();
        expect(normalizeReplyTo({ messageId: 'optimistic-9', threadId: 't1' })).toBeUndefined();
    });
    it('bounds an oversized excerpt from a client', () => {
        expect(normalizeReplyTo({ messageId: 'm1', threadId: 't1', excerpt: 'z'.repeat(10_000) })!.excerpt.length).toBe(REPLY_EXCERPT_MAX);
    });
});

describe('withNormalizedReplyTo', () => {
    it('passes other metadata through and drops an invalid replyTo', () => {
        expect(withNormalizedReplyTo({ optimisticId: 'o1', replyTo: { bogus: true } })).toEqual({ optimisticId: 'o1' });
        expect(withNormalizedReplyTo({ optimisticId: 'o1' })).toEqual({ optimisticId: 'o1' });
        expect(withNormalizedReplyTo(undefined)).toBeUndefined();
    });
});

describe('replyContextText', () => {
    it('names whose message is quoted', () => {
        expect(replyContextText({ messageId: 'm1', threadId: 't', role: 'assistant', excerpt: 'Use plan B' })).toContain(
            'your (the assistant’s) earlier message'
        );
        expect(replyContextText({ messageId: 'm1', threadId: 't', role: 'user', excerpt: '' })).toContain('their own earlier message');
    });
});
