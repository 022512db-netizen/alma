import { describe, it, expect } from 'vitest';
import type { UIMessage } from 'ai';
import { busyDispatchNote, buildEffectiveMessages, formatSentAtLocal } from './compaction-view';

function row(id: string, role: UIMessage['role'], text: string, metadata?: Record<string, unknown>) {
    return {
        id: `t--${id}`,
        message: { id, role, parts: [{ type: 'text' as const, text }] } as UIMessage,
        metadata: metadata ?? null,
    };
}

describe('buildEffectiveMessages', () => {
    it('carries actual send times to the model and summaries without mutating original text', () => {
        const source = { ...row('u1', 'user', '明天录入'), createdAt: '2026-09-13T00:01:00+08:00' };
        const out = buildEffectiveMessages([source]);
        expect(out[0].metadata).toMatchObject({ sentAt: '2026-09-12T16:01:00.000Z' });
        expect((out[0].parts[0] as { text: string }).text).toContain('2026-09-12T16:01:00.000Z');
        expect(out[0].parts[1]).toEqual(source.message.parts[0]);
    });
    it('shows sent-at as local wall-clock time so a morning message is not read as yesterday', () => {
        const source = {
            ...row('u1', 'user', '早上聊的事'),
            createdAt: '2026-09-13T07:30:00+08:00',
            metadata: { sentAtTimeZone: 'Asia/Shanghai' },
        };
        const text = (buildEffectiveMessages([source])[0].parts[0] as { text: string }).text;
        expect(text).toContain('2026-09-13 07:30:00 Sun (Asia/Shanghai, UTC+08:00) sender local time');
        expect(text).toContain('2026-09-12T23:30:00.000Z');
    });
    it('falls back to the host zone, and to bare UTC only when no zone resolves', () => {
        expect(formatSentAtLocal('2026-09-12T23:30:00.000Z', null, 'Asia/Tokyo')).toBe(
            '2026-09-13 08:30:00 Sun (Asia/Tokyo, UTC+09:00) host local time; sender timezone not recorded'
        );
        expect(formatSentAtLocal('2026-09-12T23:30:00.000Z', 'Not/AZone', 'UTC')).toContain('2026-09-12 23:30:00 Sat (UTC, UTC+00:00)');
    });
    it('keeps the original parts after the sent-at prefix', () => {
        const source = { ...row('u1', 'user', '明天录入'), createdAt: '2026-09-13T00:01:00+08:00' };
        const out = buildEffectiveMessages([source]);
        expect(out[0].parts[1]).toEqual(source.message.parts[0]);
        expect(source.message.parts).toHaveLength(1);
    });
    it('does not invent a send time for invalid or missing stored timestamps', () => {
        const source = { ...row('u1', 'user', 'hi'), createdAt: 'invalid' };
        expect(buildEffectiveMessages([source])[0]).toBe(source.message);
    });
    it('passes regular messages through', () => {
        const out = buildEffectiveMessages([row('u1', 'user', 'hi'), row('a1', 'assistant', 'hello')]);
        expect(out.map(m => m.id)).toEqual(['u1', 'a1']);
    });

    it('skips compacted messages', () => {
        const out = buildEffectiveMessages([row('u1', 'user', 'old', { isCompacted: true }), row('u2', 'user', 'new')]);
        expect(out.map(m => m.id)).toEqual(['u2']);
    });

    it('re-materializes an indicator WITH a summary as a marked user message, keeping the indicator id', () => {
        const out = buildEffectiveMessages([
            row('ind1', 'assistant', '🗜️ Context Compacted', { isCompactionIndicator: true, compactionSummary: 'THE SUMMARY' }),
            row('u2', 'user', 'next'),
        ]);
        expect(out).toHaveLength(2);
        expect(out[0].id).toBe('ind1');
        expect(out[0].role).toBe('user');
        const text = (out[0].parts[0] as { text: string }).text;
        expect(text).toContain('<context_from_earlier_conversation>');
        expect(text).toContain('THE SUMMARY');
        expect((out[0].metadata as { isCompactionSummary?: boolean })?.isCompactionSummary).toBe(true);
    });

    it('drops an indicator WITHOUT a summary entirely (never leaks the divider text)', () => {
        const out = buildEffectiveMessages([
            row('ind1', 'assistant', '---\n\n🗜️ **Context Compacted**\n\n...', { isCompactionIndicator: true, compactionSummary: '' }),
            row('u2', 'user', 'next'),
        ]);
        expect(out.map(m => m.id)).toEqual(['u2']);
        expect(JSON.stringify(out)).not.toContain('Context Compacted');
    });

    it('drops an indicator whose summary is whitespace', () => {
        const out = buildEffectiveMessages([
            row('ind1', 'assistant', 'divider', { isCompactionIndicator: true, compactionSummary: '   \n ' }),
            row('u2', 'user', 'next'),
        ]);
        expect(out.map(m => m.id)).toEqual(['u2']);
    });
});

describe('buildEffectiveMessages — summary placement', () => {
    const indicator = (id: string, summary: string) => row(id, 'assistant', '🗜️', { isCompactionIndicator: true, compactionSummary: summary });

    it('places a summary where the first row it replaced was, not where the indicator row sits', () => {
        // Turn-end persisted mid-turn compaction: history compacted, bubble kept
        // (partially), indicator appended AFTER the bubble.
        const bubble = {
            id: 't--a2',
            message: {
                id: 'a2',
                role: 'assistant',
                parts: [{ type: 'step-start' }, { type: 'text', text: 'old step' }, { type: 'step-start' }, { type: 'text', text: 'kept step' }],
            } as unknown as UIMessage,
            metadata: { compactedPartsBefore: 2 },
        };
        const out = buildEffectiveMessages([
            row('u1', 'user', 'old', { isCompacted: true }),
            row('a1', 'assistant', 'old', { isCompacted: true }),
            row('u2', 'user', 'go', { isCompacted: true }),
            bubble,
            indicator('ind1', 'S1'),
        ]);
        expect(out.map(m => m.id)).toEqual(['ind1', 'a2']);
        expect(out[0].role).toBe('user');
        expect((out[1].parts[1] as { text: string }).text).toBe('kept step');
    });

    it('puts the summary before a partially compacted bubble even when no whole row was compacted', () => {
        const bubble = {
            id: 't--a1',
            message: {
                id: 'a1',
                role: 'assistant',
                parts: [{ type: 'step-start' }, { type: 'text', text: 'x' }, { type: 'step-start' }, { type: 'text', text: 'y' }],
            } as unknown as UIMessage,
            metadata: { compactedPartsBefore: 2 },
        };
        const out = buildEffectiveMessages([row('u1', 'user', 'go'), bubble, indicator('ind1', 'S1')]);
        expect(out.map(m => m.id)).toEqual(['u1', 'ind1', 'a1']);
    });

    it('keeps later, uncompacted rows after the summary and scopes each summary to its own compacted run', () => {
        const out = buildEffectiveMessages([
            row('u1', 'user', 'old', { isCompacted: true }),
            indicator('ind1', 'S1'),
            row('u2', 'user', 'mid'),
            row('a2', 'assistant', 'mid', { isCompacted: true }),
            row('u3', 'user', 'new'),
            indicator('ind2', 'S2'),
        ]);
        expect(out.map(m => m.id)).toEqual(['ind1', 'u2', 'ind2', 'u3']);
    });

    it('a later compaction that swallows an earlier indicator moves the new summary to the head', () => {
        const out = buildEffectiveMessages([
            row('u1', 'user', 'old', { isCompacted: true }),
            row('ind1', 'assistant', '🗜️', { isCompactionIndicator: true, compactionSummary: 'S1', isCompacted: true }),
            row('u2', 'user', 'mid', { isCompacted: true }),
            row('u3', 'user', 'new'),
            indicator('ind2', 'S2'),
        ]);
        expect(out.map(m => m.id)).toEqual(['ind2', 'u3']);
        expect((out[0].parts[0] as { text: string }).text).toContain('S2');
    });

    it('an indicator with nothing compacted since the previous summary stays in place', () => {
        const out = buildEffectiveMessages([row('u1', 'user', 'a'), indicator('ind1', 'S1'), row('u2', 'user', 'b')]);
        expect(out.map(m => m.id)).toEqual(['u1', 'ind1', 'u2']);
    });
});

describe('buildEffectiveMessages — partially compacted rows (compactedPartsBefore)', () => {
    const toolPart = (n: number) => ({ type: 'tool-bash', toolCallId: `c${n}`, state: 'output-available', input: { cmd: `ls ${n}` }, output: `out ${n}` });
    const giant = (): UIMessage =>
        ({
            id: 'a1',
            role: 'assistant',
            parts: [
                { type: 'step-start' },
                toolPart(0),
                { type: 'step-start' },
                toolPart(1),
                { type: 'step-start' },
                toolPart(2),
                { type: 'text', text: 'done' },
            ],
        }) as unknown as UIMessage;

    it('slices off the compacted head and carries the offset in message metadata', () => {
        const out = buildEffectiveMessages([{ id: 't--a1', message: giant(), metadata: { compactedPartsBefore: 4 } }]);
        expect(out).toHaveLength(1);
        expect(out[0].parts.map(p => p.type)).toEqual(['step-start', 'tool-bash', 'text']);
        expect((out[0].parts[1] as { toolCallId: string }).toolCallId).toBe('c2');
        expect((out[0].metadata as { compactedPartsBefore?: number }).compactedPartsBefore).toBe(4);
    });

    it('drops the row entirely when the boundary is at or past the end', () => {
        expect(buildEffectiveMessages([{ id: 't--a1', message: giant(), metadata: { compactedPartsBefore: 7 } }])).toHaveLength(0);
        expect(buildEffectiveMessages([{ id: 't--a1', message: giant(), metadata: { compactedPartsBefore: 99 } }])).toHaveLength(0);
    });

    it('ignores non-positive or malformed offsets', () => {
        for (const bad of [0, -3, 'x', null]) {
            const out = buildEffectiveMessages([{ id: 't--a1', message: giant(), metadata: { compactedPartsBefore: bad } }]);
            expect(out[0].parts).toHaveLength(7);
        }
    });

    it('drops a row whose live tail is only an empty last step (no hollow assistant message)', () => {
        const message = {
            id: 'a1',
            role: 'assistant',
            parts: [{ type: 'step-start' }, toolPart(0), { type: 'step-start' }, { type: 'reasoning', text: 'hmm' }, { type: 'text', text: ' ' }],
        } as unknown as UIMessage;
        const out = buildEffectiveMessages([
            row('u1', 'user', 'go'),
            { id: 't--a1', message, metadata: { compactedPartsBefore: 2 } },
            row('ind1', 'assistant', '🗜️', { isCompactionIndicator: true, compactionSummary: 'S1' }),
        ]);
        expect(out.map(m => m.id)).toEqual(['u1', 'ind1']);
    });
});

describe('buildEffectiveMessages — a compaction re-run over the same rows', () => {
    const covering = (ids: string[], summary: string) => ({
        isCompactionIndicator: true,
        compactionSummary: summary,
        compactedMessageIds: ids.map(id => `t--${id}`),
    });

    it('collapses repeated indicators over the same rows into the one leading summary (newest wins)', () => {
        // A retry that restarted from the stale prompt compacted u1/a1 three times.
        const out = buildEffectiveMessages([
            row('u1', 'user', 'old', { isCompacted: true }),
            row('a1', 'assistant', 'old answer', { isCompacted: true }),
            row('u2', 'user', 'kept'),
            row('a2', 'assistant', 'kept answer'),
            row('u3', 'user', '把所有修改先递交了'),
            row('ind1', 'assistant', '🗜️', covering(['u1', 'a1'], 'S1')),
            row('ind2', 'assistant', '🗜️', covering(['u1', 'a1'], 'S2')),
            row('ind3', 'assistant', '🗜️', covering(['u1', 'a1'], 'S3')),
        ]);
        expect(out.map(m => m.id)).toEqual(['ind3', 'u2', 'a2', 'u3']);
        expect(JSON.stringify(out[0])).toContain('S3');
    });

    it('keeps a later indicator that covers new rows (a real second compaction)', () => {
        const out = buildEffectiveMessages([
            row('u1', 'user', 'old', { isCompacted: true }),
            row('ind1', 'assistant', '🗜️', covering(['u1'], 'S1')),
            row('u2', 'user', 'more', { isCompacted: true }),
            row('u3', 'user', 'live'),
            row('ind2', 'assistant', '🗜️', covering(['u2'], 'S2')),
        ]);
        expect(out.map(m => m.id)).toEqual(['ind1', 'ind2', 'u3']);
    });

    it('keeps a slot-less indicator whose rows the previous summary did not cover', () => {
        const out = buildEffectiveMessages([
            row('u1', 'user', 'old', { isCompacted: true }),
            row('ind1', 'assistant', '🗜️', covering(['u1'], 'S1')),
            row('u2', 'user', 'live'),
            row('ind2', 'assistant', '🗜️', covering(['zz'], 'S2')),
        ]);
        expect(out.map(m => m.id)).toEqual(['ind1', 'u2', 'ind2']);
    });
});

describe('buildEffectiveMessages: replies', () => {
    const replyTo = { messageId: 'a1', threadId: 't', role: 'assistant', excerpt: 'Option B is cheaper' };

    it('puts the quoted message in front of a reply, after the sent-at line', () => {
        const reply = { ...row('u2', 'user', 'do this one', { replyTo }), createdAt: '2026-09-13T00:01:00Z' };
        const out = buildEffectiveMessages([row('a1', 'assistant', 'Option B is cheaper'), reply]);
        const texts = out[1].parts.map(p => (p as { text: string }).text);
        expect(texts[0]).toContain('[Message sent-at:');
        expect(texts[1]).toContain('replying to your (the assistant’s) earlier message (message id a1)');
        expect(texts[1]).toContain('> Option B is cheaper');
        expect(texts[2]).toBe('do this one');
    });

    it('keeps the quote after the original has been compacted away', () => {
        const out = buildEffectiveMessages([
            row('a1', 'assistant', 'Option B is cheaper', { isCompacted: true }),
            row('c1', 'assistant', '', { isCompactionIndicator: true, compactionSummary: 'Discussed options.' }),
            row('u2', 'user', 'do this one', { replyTo }),
        ]);
        expect(out).toHaveLength(2);
        expect((out[1].parts[0] as { text: string }).text).toContain('> Option B is cheaper');
    });

    it('ignores replyTo on assistant rows and malformed values', () => {
        const out = buildEffectiveMessages([row('a2', 'assistant', 'hi', { replyTo }), row('u3', 'user', 'x', { replyTo: { nope: 1 } })]);
        expect(out[0].parts).toHaveLength(1);
        expect(out[1].parts).toHaveLength(1);
    });
});

describe('buildEffectiveMessages: a message sent mid-turn that became a background run', () => {
    // The 2026-11-05 incident: two X links sent back to back. The second
    // arrived mid-turn, became run 959ca42393, and the main conversation's
    // model — reading a bare, unanswered user message — told the user it had
    // missed it and offered to start it again.
    const incident = () => [
        row('u1', 'user', 'https://x.com/starbits2333/status/1'),
        row('a1', 'assistant', 'Handed it to herdr.'),
        row('u-steer', 'user', 'https://x.com/ner0sss/status/2', { steering: true, personalDispatch: '959ca42393' }),
        row('u3', 'user', '你为啥会漏掉这个'),
    ];

    it('keeps both messages and tells the model which run has the second', () => {
        const out = buildEffectiveMessages(incident());
        expect(out.map(m => m.id)).toEqual(['u1', 'a1', 'u-steer', 'u3']);
        const texts = out[2].parts.map(p => (p as { text: string }).text);
        expect(texts[0]).toContain('handed to background run 959ca42393');
        expect(texts[0]).toContain("don't start it again");
        expect(texts[texts.length - 1]).toBe('https://x.com/ner0sss/status/2');
        // Nothing is said on the first, or on messages that were not dispatched.
        expect(out[0].parts).toHaveLength(1);
        expect(out[3].parts).toHaveLength(1);
    });

    it('puts the run note before a quote, and both before the text', () => {
        const replyTo = { messageId: 'a1', threadId: 't', role: 'assistant', excerpt: 'Handed it to herdr.' };
        const out = buildEffectiveMessages([row('a1', 'assistant', 'Handed it to herdr.'), row('u2', 'user', 'this too', { personalDispatch: 'r1', replyTo })]);
        const texts = out[1].parts.map(p => (p as { text: string }).text);
        expect(texts[0]).toContain('background run r1');
        expect(texts[1]).toContain('> Handed it to herdr.');
        expect(texts[2]).toBe('this too');
    });

    it('ignores the marker on assistant rows and malformed run ids', () => {
        expect(busyDispatchNote({ personalDispatch: 'a b; rm -rf' })).toBeNull();
        expect(busyDispatchNote({ personalDispatch: 7 })).toBeNull();
        expect(busyDispatchNote(null)).toBeNull();
        const out = buildEffectiveMessages([row('a2', 'assistant', 'hi', { personalDispatch: 'r1' })]);
        expect(out[0].parts).toHaveLength(1);
    });
});

describe('buildEffectiveMessages: a message sent mid-turn before its run is known', () => {
    // Saved with personalBusy at once; personalDispatch lands only once the side
    // reply (up to ~30 s) has decided. A turn started in between must not answer it.
    it('says it is handled on its own from the moment it is saved', () => {
        const out = buildEffectiveMessages([row('a1', 'assistant', 'working…'), row('u2', 'user', 'second thing', { steering: true, personalBusy: true })]);
        const texts = out[1].parts.map(p => (p as { text: string }).text);
        expect(texts[0]).toContain('handled on its own, outside your turns');
        expect(texts[0]).toContain("don't answer it or start it again");
        expect(texts[1]).toBe('second thing');
    });

    it('names the run once it is known, instead of the pending note', () => {
        const out = buildEffectiveMessages([row('u2', 'user', 'second thing', { personalBusy: true, personalDispatch: 'r9' })]);
        expect(out[0].parts).toHaveLength(2);
        expect((out[0].parts[0] as { text: string }).text).toContain('background run r9');
    });

    it('says nothing once it was handed back to the main conversation', () => {
        const out = buildEffectiveMessages([row('u2', 'user', 'second thing', { steering: true, personalBusy: false })]);
        expect(out[0].parts).toHaveLength(1);
    });
});
