import { describe, it, expect } from 'vitest';
import { buildReplyTo, citesContextText, normalizeCites, normalizeReplyTo, replyContextText, replyExcerpt, replyOrCitesContextText, withNormalizedReplyTo, REPLY_EXCERPT_MAX } from './messageReply';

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

describe('multi-cite context', () => {
    it('formats multiple quoted passages and falls back to replyTo for single/none', () => {
        const cites = normalizeCites([
            { messageId: 'a1', role: 'assistant', text: 'First point' },
            { messageId: 'u1', role: 'user', text: 'Second point' },
            { messageId: 'optimistic-1', text: 'skip' },
        ]);
        expect(cites).toHaveLength(2);
        const note = replyOrCitesContextText({
            replyTo: { messageId: 'a1', threadId: 't1', role: 'assistant', excerpt: 'First point' },
            cites,
        });
        expect(note).toBe(
            '[The user is quoting 2 passages from earlier messages:\n' +
                '1. your (the assistant’s) earlier message (message id a1):\n> First point\n' +
                '2. their own earlier message (message id u1):\n> Second point\n' +
                '"This"/"that" in their message refers to these quoted passages.]'
        );
        expect(
            replyOrCitesContextText({
                replyTo: { messageId: 'a1', threadId: 't1', role: 'assistant', excerpt: 'Only one' },
                cites: [{ messageId: 'a1', text: 'Only one' }],
            })
        ).toBe(replyContextText({ messageId: 'a1', threadId: 't1', role: 'assistant', excerpt: 'Only one' }));
        expect(citesContextText(cites)).toBe(note);
    });
});

// Each quoted passage can carry the user's own reply to it (desktop's per-quote
// reply box); the model reads every passage with its reply (Discord: 一个喷嚏是思念).
describe('cite notes', () => {
    it('pairs each passage with its reply, even for one passage', () => {
        const cites = normalizeCites([
            { messageId: 'a1', role: 'assistant', text: 'Which language?', note: '  Python ' },
            { messageId: 'a1', role: 'assistant', text: 'A database?', note: 'yes, SQLite' },
        ]);
        expect(cites[0].note).toBe('Python');
        expect(replyOrCitesContextText({ cites })).toBe("[The user is quoting 2 passages from earlier messages, with a reply under each one they answered:\n1. your (the assistant’s) earlier message (message id a1):\n> Which language?\nThe user's reply to this passage: Python\n2. your (the assistant’s) earlier message (message id a1):\n> A database?\nThe user's reply to this passage: yes, SQLite\nEach reply is about the passage above it; answer them one by one. Their message may repeat the replies as numbered lines.]");
        expect(
            replyOrCitesContextText({ cites: [{ messageId: 'a1', role: 'assistant', text: 'Which language?', note: 'Go' }] })
        ).toBe("[The user is quoting a passage from earlier messages, with a reply under each one they answered:\n1. your (the assistant’s) earlier message (message id a1):\n> Which language?\nThe user's reply to this passage: Go\nEach reply is about the passage above it; answer them one by one. Their message may repeat the replies as numbered lines.]");
    });
});
