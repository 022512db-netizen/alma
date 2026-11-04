/**
 * Compaction across a generation retry, end to end over stored rows.
 *
 * Discord (ferock4669, long coding thread): three "11 messages summarized"
 * dividers in a row, then no reply at all. The pre-send auto-compaction of
 * each attempt persisted its marks and an indicator, but only rewrote the
 * attempt's local prompt; the retry (empty stream from the provider) started
 * again from the prompt read before the turn -- the full history -- so it
 * re-compacted the same rows, wrote another indicator, and so on until the
 * retries ran out.
 *
 * The thread store here is the real row shape: `${threadId}--${uiId}` ids,
 * `isCompacted` / `compactedPartsBefore` marks from planCompactionMarks (the
 * same planner persistCompactionResult uses), an indicator carrying the
 * summary, and buildEffectiveMessages as the one view the model gets. The
 * turn driver mirrors executeWithRetry: per attempt, a pre-send threshold
 * check + compactContext + persist, then the provider call.
 */
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { streamText } from 'ai';
import type { UIMessage } from 'ai';

import { buildEffectiveMessages, planCompactionMarks, type CompactionViewRow } from './compaction-view';
import { compactContext, type CompactionResult } from './context-compactor';
import { retryPromptAfterFailedAttempt } from './retryResume';
import { estimateTotalContextTokens } from './token-counter';

vi.mock('ai', async importOriginal => {
    const actual = await importOriginal<typeof import('ai')>();
    return { ...actual, streamText: vi.fn() };
});
const streamTextMock = vi.mocked(streamText);
const mockSummary = (text: string) =>
    ({ text: Promise.resolve(text), finishReason: Promise.resolve('stop'), consumeStream: async () => {} }) as unknown as ReturnType<typeof streamText>;

const THREAD = 't';
const WINDOW = 128_000;
const THRESHOLD = 80;
const SYSTEM = 'You are a coding agent.';

type Row = CompactionViewRow & { metadata: Record<string, unknown> | null };

let clock = Date.parse('2026-11-01T08:00:00Z');
const stamp = () => new Date((clock += 60_000)).toISOString();

const toolTurn = (id: string, steps: number, size: number): UIMessage =>
    ({
        id,
        role: 'assistant',
        parts: [
            ...Array.from({ length: steps }, (_, n) => [
                { type: 'step-start' },
                {
                    type: 'tool-Bash',
                    toolCallId: `${id}-call-${n}`,
                    state: 'output-available',
                    input: { command: `sed -n 1,400p src/file${n}.ts` },
                    output: `${'x'.repeat(size)}`,
                },
            ]).flat(),
            { type: 'text', text: `done with ${id}` },
        ],
    }) as UIMessage;
const ask = (id: string, text: string): UIMessage => ({ id, role: 'user', parts: [{ type: 'text', text }] }) as UIMessage;

class ThreadStore {
    rows: Row[] = [];
    add(message: UIMessage, metadata: Record<string, unknown> | null = null): Row {
        const row: Row = { id: `${THREAD}--${message.id}`, message, metadata, createdAt: stamp() };
        this.rows.push(row);
        return row;
    }
    remove(uiId: string) {
        this.rows = this.rows.filter(row => row.message.id !== uiId);
    }
    /** persistCompactionResult, over the shared planner. */
    persist(result: CompactionResult) {
        const marks = planCompactionMarks(THREAD, result, this.rows);
        for (const row of this.rows) {
            if (marks.compacted.includes(row.id)) row.metadata = { ...row.metadata, isCompacted: true };
            const partial = marks.partial.find(p => p.dbId === row.id);
            if (partial) row.metadata = { ...row.metadata, compactedPartsBefore: partial.keepFromPart };
        }
        this.add(
            {
                id: `compaction-${clock}`,
                role: 'assistant',
                parts: [{ type: 'text', text: `${result.compactedMessageCount} messages summarized` }],
            } as UIMessage,
            {
                isCompactionIndicator: true,
                compactedMessageCount: result.compactedMessageCount,
                compactedMessageIds: marks.compactedDbIds,
                compactionSummary: result.summary,
            }
        );
    }
    indicators() {
        return this.rows.filter(row => row.metadata?.isCompactionIndicator);
    }
    view() {
        return buildEffectiveMessages(this.rows);
    }
}

const tokens = (messages: UIMessage[]) => estimateTotalContextTokens(SYSTEM, messages);
const percent = (messages: UIMessage[]) => (tokens(messages) / WINDOW) * 100;
// The summary itself, not the ack compactContext puts after it.
const summaries = (messages: UIMessage[]) =>
    messages.filter(m => m.role === 'user' && (m.metadata as { isCompactionSummary?: boolean } | undefined)?.isCompactionSummary);

/** The pre-send auto-compaction of one attempt (executeGeneration). */
async function preSend(store: ThreadStore, messages: UIMessage[]): Promise<UIMessage[]> {
    if (percent(messages) < THRESHOLD) return messages;
    const result = await compactContext(messages, SYSTEM, { targetTokenLimit: WINDOW * 0.5, keepRecentMessages: 2, model: {} as never });
    if (!result.success || result.compactedMessageCount === 0) return messages;
    store.persist(result);
    return result.compactedMessages;
}

type Failure = 'empty' | 'timeout';

/**
 * One turn through executeWithRetry. `failures` are what the provider does on
 * the first attempts; the attempt after them succeeds. `fixed: false` is the
 * pre-fix retry, which restarted from the stale prompt.
 */
async function runTurn(store: ThreadStore, failures: Failure[], fixed: boolean) {
    let messages = store.view();
    const requests: UIMessage[][] = [];
    for (let attempt = 0; attempt < 3; attempt++) {
        const request = await preSend(store, messages);
        requests.push(request);
        const failure = failures[attempt];
        const bubble = `a-turn-${clock}-${attempt}`;
        if (!failure) {
            store.add({ id: bubble, role: 'assistant', parts: [{ type: 'text', text: '已提交所有修改。' }] } as UIMessage);
            return { requests, replied: true };
        }
        if (failure === 'empty') {
            // The empty bubble is discarded (discardFailedAssistantMessage).
            if (fixed) {
                const next = retryPromptAfterFailedAttempt(messages, store.rows, store.view());
                if (next.rebased) messages = next.messages;
            }
            continue;
        }
        // A timeout keeps the partial bubble; the retry resumes from it.
        store.add(toolTurn(bubble, 3, 200));
        if (fixed) {
            messages = retryPromptAfterFailedAttempt(messages, store.rows, store.view()).messages;
        } else {
            // The pre-fix fold-in: append what is new, keep everything else.
            const known = new Set(messages.map(m => m.id));
            messages = [...messages, ...store.view().filter(m => !known.has(m.id))];
        }
    }
    return { requests, replied: false };
}

/** The user's thread: a long run of tool-heavy turns, then the two last asks. */
function longCodingThread(): ThreadStore {
    const store = new ThreadStore();
    for (let turn = 0; turn < 5; turn++) {
        store.add(ask(`u${turn}`, `step ${turn}: refactor the module`));
        store.add(toolTurn(`a${turn}`, 40, 2_400));
    }
    store.add(ask('u5', '超过500行的文件要进行合理的拆分'));
    store.add(toolTurn('a5', 6, 2_400));
    store.add(ask('u6', '把所有修改先递交了'));
    return store;
}

describe('compaction across a generation retry', () => {
    beforeEach(() => {
        streamTextMock.mockReset();
        streamTextMock.mockImplementation(() => mockSummary('## Conversation Summary\n\nRefactoring the module; files over 500 lines are being split.'));
    });

    it('reproduces the report on the pre-fix retry: the same rows compacted once per attempt, the summary sent twice', async () => {
        const store = longCodingThread();
        expect(percent(store.view())).toBeGreaterThan(THRESHOLD);

        const { requests, replied } = await runTurn(store, ['empty', 'empty', 'empty'], false);
        expect(replied).toBe(false);

        // Three dividers, each over the very same rows.
        const indicators = store.indicators();
        expect(indicators).toHaveLength(3);
        const counts = indicators.map(row => row.metadata!.compactedMessageCount);
        expect(new Set(counts).size).toBe(1);
        expect(indicators[1].metadata!.compactedMessageIds).toEqual(indicators[0].metadata!.compactedMessageIds);
        // Every attempt started from the full history again.
        expect(streamTextMock).toHaveBeenCalledTimes(3);
        expect(requests.every(request => percent(request) < THRESHOLD)).toBe(true);
    });

    it('with the fix, three empty streams still leave exactly one divider', async () => {
        const store = longCodingThread();
        const { replied } = await runTurn(store, ['empty', 'empty', 'empty'], true);
        expect(replied).toBe(false);
        expect(store.indicators()).toHaveLength(1);
        expect(streamTextMock).toHaveBeenCalledTimes(1);
    });

    it('a damaged thread (three dividers over the same rows) reads as one leading summary', async () => {
        const store = longCodingThread();
        await runTurn(store, ['empty', 'empty', 'empty'], false);
        const view = store.view();
        expect(summaries(view)).toHaveLength(1);
        expect(view[0]).toBe(summaries(view)[0]);
        // The newest re-run's summary stands in place, nothing lands after the ask.
        expect(view[0].id).toBe(store.indicators()[2].message.id);
        expect(view[view.length - 1].id).toBe('u6');
    });

    it('auto-compaction, then empty streams: the retry continues on the compacted prompt and the turn replies', async () => {
        const store = longCodingThread();
        const before = tokens(store.view());

        const { requests, replied } = await runTurn(store, ['empty', 'empty'], true);

        expect(replied).toBe(true);
        expect(store.indicators()).toHaveLength(1);
        expect(streamTextMock).toHaveBeenCalledTimes(1);
        // Each retry sent the compacted prompt: one leading summary, no compacted row.
        const compacted = new Set(store.rows.filter(r => r.metadata?.isCompacted).map(r => r.message.id));
        for (const request of requests) {
            expect(tokens(request)).toBeLessThan(before / 2);
            expect(summaries(request)).toHaveLength(1);
            expect(request[0]).toBe(summaries(request)[0]);
            expect(request.some(m => compacted.has(m.id))).toBe(false);
            expect(request[request.length - 1].id).toBe('u6');
        }

        // And the next turn's request stays compacted: no re-compaction, no summary twice.
        store.add(ask('u7', '继续'));
        const next = await runTurn(store, [], true);
        expect(next.replied).toBe(true);
        expect(store.indicators()).toHaveLength(1);
        expect(percent(next.requests[0])).toBeLessThan(THRESHOLD);
        expect(summaries(next.requests[0])).toHaveLength(1);
    });

    it('auto-compaction, then a timeout: the retry resumes the partial bubble on the compacted prompt', async () => {
        const store = longCodingThread();
        const fixed = await runTurn(store, ['timeout'], true);
        const retry = fixed.requests[1];
        expect(store.indicators()).toHaveLength(1);
        expect(retry[0]).toBe(summaries(retry)[0]);
        expect(summaries(retry)).toHaveLength(1);
        expect(retry.map(m => m.id).slice(-2)[0]).toBe('u6');
        expect(retry[retry.length - 1].role).toBe('assistant');
        expect(percent(retry)).toBeLessThan(THRESHOLD);

        // Pre-fix: the whole history plus the new summary folded in after it.
        streamTextMock.mockClear();
        const stale = longCodingThread();
        const old = await runTurn(stale, ['timeout'], false);
        const oldRetry = old.requests[1];
        const compacted = new Set(stale.rows.filter(r => r.metadata?.isCompacted).map(r => r.message.id));
        expect(oldRetry.some(m => compacted.has(m.id)) || stale.indicators().length > 1).toBe(true);
    });

    it('manual compaction, then one reply: the next request is still the compacted one', async () => {
        const store = longCodingThread();
        store.rows.pop(); // the thread ends on a reply, as when /compact is pressed
        store.add({ id: 'a-last', role: 'assistant', parts: [{ type: 'text', text: '拆分完成。' }] } as UIMessage);
        const before = tokens(store.view());

        // compactThread: the effective view, compacted and persisted.
        const result = await compactContext(store.view(), SYSTEM, { targetTokenLimit: WINDOW * 0.5, keepRecentMessages: 2, model: {} as never });
        expect(result.success).toBe(true);
        store.persist(result);
        const afterCompact = tokens(store.view());
        expect(afterCompact).toBeLessThan(before / 2);

        store.add(ask('u6', '把所有修改先递交了'));
        const reply = await runTurn(store, [], true);
        expect(reply.replied).toBe(true);
        expect(tokens(reply.requests[0])).toBeLessThan(before / 2);

        store.add(ask('u7', '继续'));
        const next = await runTurn(store, [], true);
        expect(tokens(next.requests[0])).toBeLessThan(before / 2);
        expect(summaries(next.requests[0])).toHaveLength(1);
        expect(store.indicators()).toHaveLength(1);
    });
});
