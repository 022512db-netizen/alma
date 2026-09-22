import { describe, expect, test, vi } from 'vitest';
import type { UIMessage } from 'ai';
import type { MessageDelta, SubagentStreamContext } from '@/types/streaming';
import { subagentAccumulator, type LiveSubagentSnapshot } from './subagentAccumulator';
import { subagentRunKey } from './subagentMessageUtils';

const THREAD = 'thread-1';

function ctx(taskId: string): SubagentStreamContext {
    return {
        taskId,
        threadId: THREAD,
        parentMessageId: 'parent-1',
        parentToolCallId: `call-${taskId}`,
        subagentMessageId: `subagent-${taskId}-1000`,
    };
}

/** Entries are keyed by run (subagentMessageId), matching ctx(). */
const run = (taskId: string) => `subagent-${taskId}-1000`;

function textAppend(seq: number, partIndex: number, text: string): MessageDelta {
    return { type: 'text_append', messageId: 'm', threadId: THREAD, seq, partIndex, partType: 'text', text };
}

function toolInputAppend(seq: number, partIndex: number, text: string): MessageDelta {
    return { type: 'tool_input_append', messageId: 'm', threadId: THREAD, seq, partIndex, inputKey: 'command', text };
}

function baseMessage(id: string): UIMessage {
    return {
        id,
        role: 'assistant',
        parts: [
            { type: 'text', text: 'Auditing ' },
            { type: 'tool-Bash', toolCallId: 'bash-1', state: 'input-streaming', input: { command: 'ls -' } } as never,
        ],
    };
}

function deferred<T>() {
    let resolve!: (value: T) => void;
    let reject!: (error: unknown) => void;
    const promise = new Promise<T>((res, rej) => {
        resolve = res;
        reject = rej;
    });
    return { promise, resolve, reject };
}

async function flushMicrotasks() {
    for (let i = 0; i < 5; i++) await Promise.resolve();
}

describe('subagentAccumulator hydration (deltas arriving without a base)', () => {
    test('a delta for an unknown task parks instead of applying onto empty parts, and exposes nothing to React', () => {
        const taskId = `t-${Math.random()}`;
        subagentAccumulator.setSnapshotLoader(undefined);
        const onChange = vi.fn();
        subagentAccumulator.setOnChange(onChange);

        subagentAccumulator.applyDeltas({ context: ctx(taskId), deltas: [textAppend(41, 0, 'la')] });

        expect(subagentAccumulator.isHydrating(run(taskId))).toBe(true);
        expect(subagentAccumulator.getSubagent(run(taskId))).toBeNull();
        expect(subagentAccumulator.getStreamingSubagentsByThread(THREAD).some(s => s.taskId === taskId)).toBe(false);
        expect(onChange).not.toHaveBeenCalled();

        subagentAccumulator.setOnChange(undefined);
        subagentAccumulator.cleanup(run(taskId));
    });

    test('the live snapshot seeds the transcript and replays only the parked deltas beyond its seq', async () => {
        const taskId = `t-${Math.random()}`;
        const pending = deferred<LiveSubagentSnapshot[]>();
        const loader = vi.fn(() => pending.promise);
        subagentAccumulator.setSnapshotLoader(loader);
        const onChange = vi.fn();
        subagentAccumulator.setOnChange(onChange);

        // Renderer joined at seq 40; 41 is already inside the snapshot, 42/43 are not.
        subagentAccumulator.applyDeltas({ context: ctx(taskId), deltas: [textAppend(41, 0, 'DUP')] });
        subagentAccumulator.applyDeltas({ context: ctx(taskId), deltas: [toolInputAppend(43, 1, 'la'), textAppend(42, 0, 'the sim')] });
        expect(loader).toHaveBeenCalledTimes(1);
        expect(loader).toHaveBeenCalledWith(THREAD);

        pending.resolve([{ context: ctx(taskId), lastSeq: 41, message: baseMessage(`subagent-${taskId}-1000`) }]);
        await flushMicrotasks();

        const subagent = subagentAccumulator.getSubagent(run(taskId));
        expect(subagent).not.toBeNull();
        expect(subagent!.isStreaming).toBe(true);
        const parts = subagent!.message.parts as Array<Record<string, unknown>>;
        expect(parts[0].text).toBe('Auditing the sim');
        expect((parts[1].input as Record<string, unknown>).command).toBe('ls -la');
        expect(subagentAccumulator.isHydrating(run(taskId))).toBe(false);
        expect(onChange).toHaveBeenCalledWith(run(taskId), expect.objectContaining({ taskId }), THREAD);

        // Subsequent deltas apply normally.
        subagentAccumulator.applyDeltas({ context: ctx(taskId), deltas: [textAppend(44, 0, 'ulation')] });
        expect((subagentAccumulator.getSubagent(run(taskId))!.message.parts[0] as { text: string }).text).toBe('Auditing the simulation');

        subagentAccumulator.setOnChange(undefined);
        subagentAccumulator.setSnapshotLoader(undefined);
        subagentAccumulator.cleanup(run(taskId));
    });

    test('one snapshot request hydrates every parked task of the thread', async () => {
        const a = `t-${Math.random()}`;
        const b = `t-${Math.random()}`;
        const pending = deferred<LiveSubagentSnapshot[]>();
        const loader = vi.fn(() => pending.promise);
        subagentAccumulator.setSnapshotLoader(loader);

        subagentAccumulator.applyDeltas({ context: ctx(a), deltas: [textAppend(5, 0, 'A')] });
        subagentAccumulator.applyDeltas({ context: ctx(b), deltas: [textAppend(9, 0, 'B')] });
        expect(loader).toHaveBeenCalledTimes(1);

        pending.resolve([
            { context: ctx(a), lastSeq: 4, message: { id: 'x', role: 'assistant', parts: [{ type: 'text', text: 'a:' }] } },
            { context: ctx(b), lastSeq: 8, message: { id: 'y', role: 'assistant', parts: [{ type: 'text', text: 'b:' }] } },
        ]);
        await flushMicrotasks();

        expect((subagentAccumulator.getSubagent(run(a))!.message.parts[0] as { text: string }).text).toBe('a:A');
        expect((subagentAccumulator.getSubagent(run(b))!.message.parts[0] as { text: string }).text).toBe('b:B');
        // The renderer keeps the id it was streaming under, not the server's copy.
        expect(subagentAccumulator.getSubagent(run(a))!.message.id).toBe(`subagent-${a}-1000`);

        subagentAccumulator.setSnapshotLoader(undefined);
        subagentAccumulator.cleanup(run(a));
        subagentAccumulator.cleanup(run(b));
    });

    test('completion with a final message wins over a snapshot still in flight', async () => {
        const taskId = `t-${Math.random()}`;
        const pending = deferred<LiveSubagentSnapshot[]>();
        subagentAccumulator.setSnapshotLoader(() => pending.promise);

        subagentAccumulator.applyDeltas({ context: ctx(taskId), deltas: [textAppend(3, 0, 'x')] });
        const final: UIMessage = { id: 'srv', role: 'assistant', parts: [{ type: 'text', text: 'done.' }] };
        subagentAccumulator.completeSubagent(ctx(taskId), final);

        expect(subagentAccumulator.getSubagent(run(taskId))).toMatchObject({ isStreaming: false });
        expect((subagentAccumulator.getSubagent(run(taskId))!.message.parts[0] as { text: string }).text).toBe('done.');

        pending.resolve([{ context: ctx(taskId), lastSeq: 2, message: { id: 'srv', role: 'assistant', parts: [{ type: 'text', text: 'stale' }] } }]);
        await flushMicrotasks();
        expect((subagentAccumulator.getSubagent(run(taskId))!.message.parts[0] as { text: string }).text).toBe('done.');

        subagentAccumulator.setSnapshotLoader(undefined);
        subagentAccumulator.cleanup(run(taskId));
    });

    test('completion without a final message drops a parked entry rather than publishing empty parts', () => {
        const taskId = `t-${Math.random()}`;
        subagentAccumulator.setSnapshotLoader(undefined);
        const onChange = vi.fn();
        subagentAccumulator.setOnChange(onChange);

        subagentAccumulator.applyDeltas({ context: ctx(taskId), deltas: [textAppend(3, 0, 'x')] });
        subagentAccumulator.completeSubagent(ctx(taskId));

        expect(subagentAccumulator.hasSubagent(run(taskId))).toBe(false);
        expect(onChange).not.toHaveBeenCalled();
        subagentAccumulator.setOnChange(undefined);
    });

    test('a failed snapshot fetch is retried on a later delta', async () => {
        vi.useFakeTimers();
        try {
            const taskId = `t-${Math.random()}`;
            const loader = vi
                .fn()
                .mockRejectedValueOnce(new Error('offline'))
                .mockResolvedValueOnce([{ context: ctx(taskId), lastSeq: 0, message: { id: 'x', role: 'assistant', parts: [{ type: 'text', text: '' }] } }]);
            subagentAccumulator.setSnapshotLoader(loader);

            subagentAccumulator.applyDeltas({ context: ctx(taskId), deltas: [textAppend(1, 0, 'a')] });
            await flushMicrotasks();
            expect(loader).toHaveBeenCalledTimes(1);

            // Within the backoff window: no new request.
            subagentAccumulator.applyDeltas({ context: ctx(taskId), deltas: [textAppend(2, 0, 'b')] });
            expect(loader).toHaveBeenCalledTimes(1);

            vi.advanceTimersByTime(1500);
            subagentAccumulator.applyDeltas({ context: ctx(taskId), deltas: [textAppend(3, 0, 'c')] });
            expect(loader).toHaveBeenCalledTimes(2);
            await flushMicrotasks();

            expect((subagentAccumulator.getSubagent(run(taskId))!.message.parts[0] as { text: string }).text).toBe('abc');
            subagentAccumulator.setSnapshotLoader(undefined);
            subagentAccumulator.cleanup(run(taskId));
        } finally {
            vi.useRealTimers();
        }
    });

    test('initMessage still creates a live entry that applies deltas directly', () => {
        const taskId = `t-${Math.random()}`;
        const loader = vi.fn();
        subagentAccumulator.setSnapshotLoader(loader);

        subagentAccumulator.initMessage({ context: ctx(taskId), message: { id: 'x', role: 'assistant', parts: [{ type: 'text', text: '' }] } });
        subagentAccumulator.applyDeltas({ context: ctx(taskId), deltas: [textAppend(1, 0, 'hi')] });

        expect(loader).not.toHaveBeenCalled();
        expect((subagentAccumulator.getSubagent(run(taskId))!.message.parts[0] as { text: string }).text).toBe('hi');
        subagentAccumulator.setSnapshotLoader(undefined);
        subagentAccumulator.cleanup(run(taskId));
    });
});

describe('subagentAccumulator late join (seeding from live snapshots) and Bash output streaming', () => {
    function bashOutput(seq: number, stdout: string): MessageDelta {
        return {
            type: 'tool_output_streaming',
            messageId: 'm',
            threadId: THREAD,
            seq,
            partIndex: -1,
            toolCallId: 'bash-1',
            stream: { stdout },
        };
    }

    test('seedLive publishes an in-flight agent as streaming at the snapshot seq, once', () => {
        const taskId = `t-${Math.random()}`;
        const onChange = vi.fn();
        subagentAccumulator.setOnChange(onChange);
        const snapshot: LiveSubagentSnapshot = { context: ctx(taskId), lastSeq: 7, message: baseMessage('server-id') };

        subagentAccumulator.seedLive(snapshot);
        subagentAccumulator.seedLive(snapshot);

        const live = subagentAccumulator.getSubagent(run(taskId))!;
        expect(live.isStreaming).toBe(true);
        expect(live.message.id).toBe(`subagent-${taskId}-1000`);
        expect(subagentAccumulator.getStreamingSubagentsByThread(THREAD).map(s => s.taskId)).toContain(taskId);
        expect(onChange).toHaveBeenCalledTimes(1);

        // Deltas at or below the snapshot seq are already in the snapshot; later ones apply.
        subagentAccumulator.applyDeltas({ context: ctx(taskId), deltas: [textAppend(7, 0, 'STALE'), textAppend(8, 0, 'now')] });
        expect((subagentAccumulator.getSubagent(run(taskId))!.message.parts[0] as { text: string }).text).toBe('Auditing now');

        subagentAccumulator.setOnChange(undefined);
        subagentAccumulator.cleanup(run(taskId));
    });

    test('seedLive never clobbers a transcript that is already live', () => {
        const taskId = `t-${Math.random()}`;
        subagentAccumulator.initMessage({ context: ctx(taskId), message: baseMessage('x') });
        subagentAccumulator.applyDeltas({ context: ctx(taskId), deltas: [textAppend(1, 0, 'files')] });

        subagentAccumulator.seedLive({ context: ctx(taskId), lastSeq: 0, message: baseMessage('older') });

        expect((subagentAccumulator.getSubagent(run(taskId))!.message.parts[0] as { text: string }).text).toBe('Auditing files');
        subagentAccumulator.cleanup(run(taskId));
    });

    test('Bash output streaming attaches to the tool part by toolCallId and ignores the seq gate', () => {
        const taskId = `t-${Math.random()}`;
        subagentAccumulator.seedLive({ context: ctx(taskId), lastSeq: 40, message: baseMessage('x') });

        // The bash stream has its own counter (it started at 1 in the parent
        // turn), so it must not be dropped as "already seen" nor advance lastSeq.
        subagentAccumulator.applyDeltas({ context: ctx(taskId), deltas: [bashOutput(1, 'step1\n'), bashOutput(2, 'step2\n')] });

        const part = subagentAccumulator.getSubagent(run(taskId))!.message.parts[1] as { state?: string; streamingOutput?: { stdout: string; stderr: string } };
        expect(part.streamingOutput).toEqual({ stdout: 'step1\nstep2\n', stderr: '' });

        // Bash part-state updates ride the same out-of-band counter.
        subagentAccumulator.applyDeltas({
            context: ctx(taskId),
            deltas: [
                {
                    type: 'part_update',
                    messageId: 'm',
                    threadId: THREAD,
                    seq: 3,
                    partIndex: -1,
                    toolCallId: 'bash-1',
                    updates: { state: 'approval-requested' },
                },
            ],
        });
        expect((subagentAccumulator.getSubagent(run(taskId))!.message.parts[1] as { state?: string }).state).toBe('approval-requested');

        subagentAccumulator.applyDeltas({ context: ctx(taskId), deltas: [textAppend(41, 0, 'next')] });
        expect((subagentAccumulator.getSubagent(run(taskId))!.message.parts[0] as { text: string }).text).toBe('Auditing next');

        subagentAccumulator.cleanup(run(taskId));
    });
});

describe('subagentAccumulator runs of a resumed agent', () => {
    test('a resumed run (same taskId, new Task call) does not overwrite the finished run', () => {
        const taskId = `t-${Math.random()}`;
        const first: SubagentStreamContext = { ...ctx(taskId), parentToolCallId: 'call-1', subagentMessageId: `subagent-${taskId}-1000` };
        const resumed: SubagentStreamContext = { ...ctx(taskId), parentToolCallId: 'call-2', subagentMessageId: `subagent-${taskId}-2000` };

        subagentAccumulator.initMessage({
            context: first,
            message: { id: first.subagentMessageId, role: 'assistant', parts: [{ type: 'text', text: 'run 1' }] },
        });
        subagentAccumulator.completeSubagent(first);
        subagentAccumulator.initMessage({
            context: resumed,
            message: { id: resumed.subagentMessageId, role: 'assistant', parts: [{ type: 'text', text: 'run 2' }] },
        });

        expect(subagentAccumulator.getSubagent(first.subagentMessageId)).toMatchObject({ isStreaming: false, parentToolCallId: 'call-1' });
        expect((subagentAccumulator.getSubagent(first.subagentMessageId)!.message.parts[0] as { text: string }).text).toBe('run 1');
        expect(subagentAccumulator.getSubagent(resumed.subagentMessageId)).toMatchObject({ isStreaming: true, parentToolCallId: 'call-2' });

        subagentAccumulator.cleanup(first.subagentMessageId);
        subagentAccumulator.cleanup(resumed.subagentMessageId);
    });

    test('runs keep distinct run keys even though the server sends an empty message id', () => {
        const taskId = `t-${Math.random()}`;
        const first: SubagentStreamContext = { ...ctx(taskId), parentToolCallId: 'call-1', subagentMessageId: `subagent-${taskId}-1000` };
        const resumed: SubagentStreamContext = { ...ctx(taskId), parentToolCallId: 'call-2', subagentMessageId: `subagent-${taskId}-2000` };

        subagentAccumulator.initMessage({ context: first, message: { id: '', role: 'assistant', parts: [{ type: 'text', text: 'run 1' }] } });
        subagentAccumulator.initMessage({ context: resumed, message: { id: '', role: 'assistant', parts: [{ type: 'text', text: 'run 2' }] } });

        const runs = [subagentAccumulator.getSubagent(first.subagentMessageId)!, subagentAccumulator.getSubagent(resumed.subagentMessageId)!];
        expect(runs.map(subagentRunKey)).toEqual([first.subagentMessageId, resumed.subagentMessageId]);

        subagentAccumulator.cleanup(first.subagentMessageId);
        subagentAccumulator.cleanup(resumed.subagentMessageId);
    });
});
