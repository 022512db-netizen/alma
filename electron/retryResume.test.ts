import { describe, expect, it } from 'vitest';
import type { UIMessage } from 'ai';
import {
    isDiscardablePartialReply,
    messagesToFoldInOnRetry,
    regenerateRetryTarget,
    retryNamesTrailingUserMessage,
    retryPromptAfterFailedAttempt,
    sliceBeforeRetriedMessage,
    turnMayMarkGenerating,
} from './retryResume';

const msg = (id: string, role: UIMessage['role'], parts: UIMessage['parts'] = [{ type: 'text', text: id }]): UIMessage => ({ id, role, parts }) as UIMessage;

describe('sliceBeforeRetriedMessage', () => {
    it('drops the retried message and everything after it', () => {
        const rows = [{ id: 'u1' }, { id: 'a1' }, { id: 'u2' }, { id: 'a2' }];
        expect(sliceBeforeRetriedMessage(rows, 'u2').map(r => r.id)).toEqual(['u1', 'a1']);
    });

    it('is a no-op without a retry target, or when the target is gone', () => {
        const rows = [{ id: 'u1' }, { id: 'a1' }];
        expect(sliceBeforeRetriedMessage(rows)).toBe(rows);
        expect(sliceBeforeRetriedMessage(rows, null)).toBe(rows);
        expect(sliceBeforeRetriedMessage(rows, 'nope')).toBe(rows);
    });

    it('never slices the thread down to nothing', () => {
        const rows = [{ id: 'u1' }, { id: 'a1' }];
        expect(sliceBeforeRetriedMessage(rows, 'u1').map(r => r.id)).toEqual(['u1', 'a1']);
    });
});

describe('messagesToFoldInOnRetry', () => {
    it('returns the assistant work the interrupted attempt already persisted', () => {
        // The shape the bug produced: the prompt array holds only the user
        // message, while the database also holds the 149-step partial turn.
        const known = new Set(['u1']);
        const fresh = [
            msg('u1', 'user'),
            msg('a-partial', 'assistant', [
                { type: 'text', text: 'inspecting the repo' },
                { type: 'tool-Bash', toolCallId: 'Bash_0', state: 'input-available', input: { command: 'ls' } },
            ] as unknown as UIMessage['parts']),
        ];
        const added = messagesToFoldInOnRetry(known, fresh);
        expect(added.map(m => m.id)).toEqual(['a-partial']);
    });

    it('folds in nothing when the database has nothing new', () => {
        const fresh = [msg('u1', 'user'), msg('a1', 'assistant')];
        expect(messagesToFoldInOnRetry(new Set(['u1', 'a1']), fresh)).toEqual([]);
    });

    it('skips an empty assistant row rather than sending an empty content block', () => {
        const fresh = [msg('u1', 'user'), msg('a-empty', 'assistant', [])];
        expect(messagesToFoldInOnRetry(new Set(['u1']), fresh)).toEqual([]);
    });

    it('accumulates across successive retries', () => {
        const fresh = [msg('u1', 'user'), msg('a-1st', 'assistant'), msg('a-2nd', 'assistant')];
        const afterFirst = new Set(['u1', 'a-1st']);
        expect(messagesToFoldInOnRetry(afterFirst, fresh).map(m => m.id)).toEqual(['a-2nd']);
    });
});

describe('regenerateRetryTarget', () => {
    it('retries the in-flight assistant row when a regenerate lands on a live turn', () => {
        expect(regenerateRetryTarget({ regenerate: true, generating: true, inflightMessageStorageId: 't--a1' })).toBe('t--a1');
    });

    it('has nothing to replace on an idle thread or before the live turn wrote its row', () => {
        expect(regenerateRetryTarget({ regenerate: true, generating: false, inflightMessageStorageId: 't--a1' })).toBeNull();
        expect(regenerateRetryTarget({ regenerate: true, generating: true, inflightMessageStorageId: null })).toBeNull();
    });

    it('leaves plain turns and explicit retries/edits alone', () => {
        expect(regenerateRetryTarget({ generating: true, inflightMessageStorageId: 't--a1' })).toBeNull();
        expect(regenerateRetryTarget({ regenerate: true, retryOfMessageId: 't--a0', generating: true, inflightMessageStorageId: 't--a1' })).toBeNull();
        expect(regenerateRetryTarget({ regenerate: true, replaceMessageId: 't--u0', generating: true, inflightMessageStorageId: 't--a1' })).toBeNull();
    });
});

describe('retryPromptAfterFailedAttempt', () => {
    const summary = (id: string) => ({ ...msg(id, 'user'), metadata: { isCompactionSummary: true } }) as UIMessage;
    const rowOf = (message: UIMessage, metadata: Record<string, unknown> | null = null) => ({ message, metadata });

    it('folds in additively when nothing was compacted (the old behaviour)', () => {
        const current = [msg('u1', 'user'), msg('a1', 'assistant'), msg('u2', 'user')];
        // A tool step it made: text it was still writing is not folded in (below).
        const partial = msg('a2', 'assistant', [{ type: 'tool-Bash', toolCallId: 'c', state: 'output-available', input: {}, output: '' }] as unknown as UIMessage['parts']);
        const fresh = [...current, partial];
        const out = retryPromptAfterFailedAttempt(
            current,
            fresh.map(m => rowOf(m)),
            fresh
        );
        expect(out.rebased).toBe(false);
        expect(out.messages.map(m => m.id)).toEqual(['u1', 'a1', 'u2', 'a2']);
        expect(out.messages[0]).toBe(current[0]);
    });

    it('counts progress only when the folded-in attempt finished a tool step (Discord: Jerry)', () => {
        const current = [msg('u1', 'user')];
        const halfReply = msg('a1', 'assistant', [
            { type: 'text', text: 'Writing the report now' },
            { type: 'tool-Write', toolCallId: 'w1', state: 'input-streaming' },
        ] as unknown as UIMessage['parts']);
        const half = retryPromptAfterFailedAttempt(current, [rowOf(current[0]), rowOf(halfReply)], [...current, halfReply]);
        expect(half.added).toBe(1);
        expect(half.progressed).toBe(false);
        const stepped = msg('a1', 'assistant', [
            { type: 'tool-Bash', toolCallId: 'b1', state: 'output-available', input: {}, output: {} },
        ] as unknown as UIMessage['parts']);
        const step = retryPromptAfterFailedAttempt(current, [rowOf(current[0]), rowOf(stepped)], [...current, stepped]);
        expect(step.progressed).toBe(true);
    });

    it('rebases on the compaction the failed attempt persisted instead of appending the summary', () => {
        const edited = msg('u2', 'user', [{ type: 'text', text: 'screen snippet + ask' }] as UIMessage['parts']);
        const current = [msg('u1', 'user'), msg('a1', 'assistant'), edited];
        const fresh = [summary('ind1'), msg('u2', 'user')];
        const rows = [
            rowOf(current[0], { isCompacted: true }),
            rowOf(current[1], { isCompacted: true }),
            rowOf(msg('u2', 'user')),
            rowOf(msg('ind1', 'assistant'), { isCompactionIndicator: true }),
        ];
        const out = retryPromptAfterFailedAttempt(current, rows, fresh);
        expect(out.rebased).toBe(true);
        expect(out.messages.map(m => m.id)).toEqual(['ind1', 'u2']);
        // The in-memory edit on the live user message survives the rebase.
        expect(out.messages[1]).toBe(edited);
    });

    it("drops a token-limit recovery's synthetic summary for the persisted one", () => {
        const current = [
            summary('summary-1'),
            { ...msg('summary-ack-1', 'assistant'), metadata: { isCompactionSummary: true } } as UIMessage,
            msg('u2', 'user'),
        ];
        const fresh = [summary('ind1'), msg('u2', 'user')];
        const out = retryPromptAfterFailedAttempt(
            current,
            fresh.map(m => rowOf(m)),
            fresh
        );
        expect(out.rebased).toBe(true);
        expect(out.messages.map(m => m.id)).toEqual(['ind1', 'u2']);
    });

    it('takes the database row when a part boundary moved', () => {
        const whole = msg('a1', 'assistant', [
            { type: 'text', text: 'one' },
            { type: 'text', text: 'two' },
        ] as UIMessage['parts']);
        const sliced = { ...msg('a1', 'assistant', [{ type: 'text', text: 'two' }] as UIMessage['parts']), metadata: { compactedPartsBefore: 1 } } as UIMessage;
        const current = [msg('u1', 'user'), whole];
        const fresh = [msg('u1', 'user'), sliced];
        const out = retryPromptAfterFailedAttempt(
            current,
            fresh.map(m => rowOf(m)),
            fresh
        );
        expect(out.rebased).toBe(true);
        expect(out.messages[1]).toBe(sliced);
    });
});

describe('retryNamesTrailingUserMessage', () => {
    it('is a regenerate when the retry names the user message the path ends on', () => {
        expect(retryNamesTrailingUserMessage({ id: 'u2', message: { role: 'user' } }, ['u1', 'a1', 'u2'])).toBe(true);
    });
    it('stays a retry for an assistant row or an answered user message', () => {
        expect(retryNamesTrailingUserMessage({ id: 'a1', message: { role: 'assistant' } }, ['u1', 'a1'])).toBe(false);
        expect(retryNamesTrailingUserMessage({ id: 'u1', message: { role: 'user' } }, ['u1', 'a1'])).toBe(false);
        expect(retryNamesTrailingUserMessage(undefined, ['u1'])).toBe(false);
        expect(retryNamesTrailingUserMessage({ id: 'u1', message: { role: 'user' } }, [])).toBe(false);
    });
});

describe('turnMayMarkGenerating', () => {
    it('lets a live turn that still owns the thread mark it generating', () => {
        expect(turnMayMarkGenerating(new AbortController().signal, () => false)).toBe(true);
    });

    it('keeps a stopped turn from writing its model back after its prepare (X: Xezn_w)', () => {
        const c = new AbortController();
        c.abort();
        let asked = false;
        expect(
            turnMayMarkGenerating(c.signal, () => {
                asked = true;
                return false;
            })
        ).toBe(false);
        expect(asked).toBe(false);
    });

    it('keeps a turn a resend with another model took over from writing its model back', () => {
        expect(turnMayMarkGenerating(new AbortController().signal, () => true)).toBe(false);
    });
});

// Discord: Ian — a retry after STREAM_INACTIVITY_TIMEOUT sent the dead
// attempt's half-written text as the last message, an assistant prefill that
// Gemini through OpenRouter answers with HTTP 400.
describe('retryPromptAfterFailedAttempt — the dead attempt\'s unfinished text', () => {
    const rows = (ms: UIMessage[]) => ms.map(message => ({ message }));
    const tool = { type: 'tool-Bash', toolCallId: 'c1', state: 'output-available', input: { command: 'ls' }, output: 'a.go' } as unknown as UIMessage['parts'][number];

    it('drops a reply that is only text, so the prompt ends on the user', () => {
        const current = [msg('u1', 'user')];
        const fresh = [msg('u1', 'user'), msg('a1', 'assistant', [{ type: 'reasoning', text: 'hm' }, { type: 'text', text: 'Half a sen' }] as UIMessage['parts'])];
        const r = retryPromptAfterFailedAttempt(current, rows(fresh), fresh);
        expect(r.messages.map(m => m.id)).toEqual(['u1']);
    });

    it('keeps the tool steps and cuts the text after the last one', () => {
        const current = [msg('u1', 'user')];
        const a1 = msg('a1', 'assistant', [{ type: 'text', text: 'Looking.' }, tool, { type: 'step-start' }, { type: 'text', text: 'The files are' }] as UIMessage['parts']);
        const r = retryPromptAfterFailedAttempt(current, rows([current[0], a1]), [current[0], a1]);
        expect(r.messages.map(m => m.id)).toEqual(['u1', 'a1']);
        expect(r.messages[1].parts.map(p => p.type)).toEqual(['text', 'tool-Bash']);
        expect(r.progressed).toBe(true);
        // The stored reply is not touched.
        expect(a1.parts).toHaveLength(4);
    });

    it('leaves a reply that ends on a tool step, and earlier replies, alone', () => {
        const done = msg('a0', 'assistant', [{ type: 'text', text: 'Earlier answer' }] as UIMessage['parts']);
        const current = [msg('u0', 'user'), done, msg('u1', 'user')];
        const a1 = msg('a1', 'assistant', [{ type: 'text', text: 'Looking.' }, tool] as UIMessage['parts']);
        const fresh = [...current, a1];
        const r = retryPromptAfterFailedAttempt(current, rows(fresh), fresh);
        expect(r.messages[r.messages.length - 1]).toBe(a1);
        // Nothing folded in: the prompt is the one it was, even though it ends on an assistant.
        const same = retryPromptAfterFailedAttempt(current.slice(0, 2), rows(current.slice(0, 2)), current.slice(0, 2));
        expect(same.messages[1]).toBe(done);
    });

    it('trims trailing incomplete input-streaming tool args after a completed tool step', () => {
        const current = [msg('u1', 'user')];
        const partialWrite = { type: 'tool-Write', toolCallId: 'c2', state: 'input-streaming', input: { file_path: 'out.py' } } as unknown as UIMessage['parts'][number];
        const a1 = msg('a1', 'assistant', [{ type: 'text', text: 'Looking.' }, tool, { type: 'text', text: '正在生成 Excel...' }, partialWrite] as UIMessage['parts']);
        const r = retryPromptAfterFailedAttempt(current, rows([current[0], a1]), [current[0], a1]);
        expect(r.messages[1].parts.map(p => p.type)).toEqual(['text', 'tool-Bash']);
        expect(r.progressed).toBe(true);
    });
});

describe('isDiscardablePartialReply', () => {
    it('treats text/reasoning/input-streaming-only assistant messages as discardable before retry', () => {
        expect(isDiscardablePartialReply(msg('a1', 'assistant', [{ type: 'text', text: '正在生成 Excel...' }] as UIMessage['parts']))).toBe(true);
        expect(
            isDiscardablePartialReply(
                msg('a1', 'assistant', [
                    { type: 'reasoning', text: 'planning' },
                    { type: 'step-start' },
                    { type: 'text', text: '正在生成 Excel...' },
                    { type: 'tool-Write', toolCallId: 'c1', state: 'input-streaming', input: { file_path: 'x.py' } },
                ] as unknown as UIMessage['parts'])
            )
        ).toBe(true);
    });

    it('preserves assistant messages with executing/finished tools or generated files, and rejects non-assistant rows', () => {
        expect(
            isDiscardablePartialReply(
                msg('a1', 'assistant', [
                    { type: 'text', text: 'Running.' },
                    { type: 'tool-Bash', toolCallId: 'c1', state: 'input-available', input: { command: 'ls' } },
                ] as unknown as UIMessage['parts'])
            )
        ).toBe(false);
        expect(
            isDiscardablePartialReply(
                msg('a1', 'assistant', [
                    { type: 'tool-Bash', toolCallId: 'c1', state: 'output-available', input: { command: 'ls' }, output: 'ok' },
                ] as unknown as UIMessage['parts'])
            )
        ).toBe(false);
        expect(
            isDiscardablePartialReply(
                msg('a1', 'assistant', [{ type: 'file', url: 'data:image/png;base64,abc', mediaType: 'image/png' }] as unknown as UIMessage['parts'])
            )
        ).toBe(false);
        expect(isDiscardablePartialReply(msg('u1', 'user', [{ type: 'text', text: 'hi' }] as UIMessage['parts']))).toBe(false);
        expect(isDiscardablePartialReply(null)).toBe(false);
    });
});
