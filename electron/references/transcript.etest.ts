/**
 * The regression these tests exist for: a turn made of a reply, a subagent
 * report and another reply used to arrive as one undelimited paragraph under a
 * single header, so a reader could bind "FakePaidAdapter" (from the reply) to
 * "paid.py" (from the subagent) and produce an attribution that appears
 * nowhere in the thread.
 */
import { describe, it, expect } from 'vitest';
import type { UIMessage } from 'ai';
import { messageBlocks, renderMessage, renderTranscript, TRANSCRIPT_BLOCK_NOTE } from './transcript';

function msg(parts: unknown[]): UIMessage {
    return { id: 'm1', role: 'assistant', parts } as unknown as UIMessage;
}

describe('messageBlocks', () => {
    it('keeps each part as its own block instead of fusing them', () => {
        const blocks = messageBlocks(
            msg([
                { type: 'text', text: 'This phase adds FakePaidAdapter.' },
                {
                    type: 'tool-Task',
                    toolName: 'Task',
                    input: { subagent_type: 'Explore', description: 'map the router' },
                    output: { result: 'PaidAdapter Protocol is defined in research_router/paid.py.' },
                },
                { type: 'text', text: 'Done.' },
            ])
        );
        expect(blocks.map(b => b.label)).toEqual(['reply', 'subagent Explore — map the router', 'reply']);
        expect(blocks.map(b => b.index)).toEqual([1, 2, 3]);
        // The two facts live in different blocks — that separation IS the fix.
        expect(blocks[0].text).toContain('FakePaidAdapter');
        expect(blocks[0].text).not.toContain('paid.py');
        expect(blocks[1].text).toContain('paid.py');
        expect(blocks[1].text).not.toContain('FakePaidAdapter');
    });

    it('renders a boundary between adjacent text parts that used to be joined by a bare newline', () => {
        const out = renderMessage(
            'assistant',
            '2026-08-25T00:00:00Z',
            messageBlocks(
                msg([
                    { type: 'text', text: 'first' },
                    { type: 'text', text: 'second' },
                ])
            )
        );
        expect(out).not.toContain('first\nsecond');
        expect(out).toContain('[1 · reply]');
        expect(out).toContain('[2 · reply]');
    });

    it('keeps tool calls rather than dropping them silently', () => {
        const blocks = messageBlocks(
            msg([{ type: 'tool-Read', toolName: 'Read', input: { file_path: '/a/paid.py' }, output: 'class PaidAdapter(Protocol): ...' }])
        );
        expect(blocks).toHaveLength(1);
        expect(blocks[0].label).toBe('tool Read');
        expect(blocks[0].text).toContain('call:');
        expect(blocks[0].text).toContain('result:');
    });

    it('labels a Task part by its subagent, not by the tool', () => {
        const [block] = messageBlocks(
            msg([{ type: 'dynamic-tool', toolName: 'Task', input: { subagent_type: 'general-purpose' }, output: { summary: 'ok' } }])
        );
        expect(block.label).toBe('subagent general-purpose');
    });

    it('drops reasoning — scratch work is not a claim the turn stood behind', () => {
        const blocks = messageBlocks(
            msg([
                { type: 'reasoning', text: 'maybe it is in paid.py?' },
                { type: 'text', text: 'answer' },
            ])
        );
        expect(blocks).toHaveLength(1);
        expect(blocks[0].label).toBe('reply');
    });

    it('survives malformed parts without losing the well-formed ones', () => {
        const blocks = messageBlocks(msg([null, 'nope', { type: 'text', text: 'kept' }, { type: 'text', text: '   ' }]));
        expect(blocks).toHaveLength(1);
        expect(blocks[0].text).toBe('kept');
    });

    it('applies the caller transform per block, not to the joined blob', () => {
        const out = renderMessage(
            'assistant',
            'ts',
            messageBlocks(
                msg([
                    { type: 'text', text: 'a' },
                    { type: 'text', text: 'b' },
                ])
            ),
            t => t.toUpperCase()
        );
        expect(out).toContain('[1 · reply]\nA');
        expect(out).toContain('[2 · reply]\nB');
    });
});

describe('renderTranscript', () => {
    it('states the one-block-per-claim rule ahead of the transcript', () => {
        const out = renderTranscript([{ message: msg([{ type: 'text', text: 'hi' }]), createdAt: 'ts' }]);
        expect(out.startsWith(TRANSCRIPT_BLOCK_NOTE)).toBe(true);
        expect(TRANSCRIPT_BLOCK_NOTE).toMatch(/do not combine/i);
    });

    it('never merges two messages into one header', () => {
        const out = renderTranscript([
            { message: { id: 'a', role: 'user', parts: [{ type: 'text', text: 'q' }] } as unknown as UIMessage, createdAt: 't1' },
            { message: msg([{ type: 'text', text: 'a' }]), createdAt: 't2' },
        ]);
        expect(out).toContain('### user — t1');
        expect(out).toContain('### assistant — t2');
    });

    it('renders an empty message as a header with no borrowed content', () => {
        const out = renderTranscript([
            { message: msg([]), createdAt: 't1' },
            { message: msg([{ type: 'text', text: 'later' }]), createdAt: 't2' },
        ]);
        expect(out).toContain('### assistant — t1');
        expect(out.indexOf('later')).toBeGreaterThan(out.indexOf('### assistant — t2'));
    });
});
