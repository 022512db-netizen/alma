/**
 * Pins scripts/patch-ai-clone.mjs — the de-clone of ai's readUIMessageStream.
 *
 * ai@7.0.30 enqueued `structuredClone(state.message)` per chunk; on long
 * tool-heavy turns that was a 16MB-per-chunk allocation storm that OOM'd the
 * main process (measured live: Sentry high-memory-alloc-profile + user
 * Crashpad dump, 0.0.971). The patch makes readUIMessageStream yield the LIVE
 * state object instead. These tests run against the actual installed (patched)
 * package: assembly semantics must be unchanged, and the yielded snapshots
 * must all be the same live object — if an `ai` upgrade reverts the patch,
 * the identity assertion fails here before postinstall's hard-fail even runs.
 */
import { describe, expect, it } from 'vitest';
import { readUIMessageStream, type UIMessage, type UIMessageChunk } from 'ai';

function chunkStream(chunks: UIMessageChunk[]): ReadableStream<UIMessageChunk> {
    return new ReadableStream({
        start(controller) {
            for (const chunk of chunks) controller.enqueue(chunk);
            controller.close();
        },
    });
}

describe('patched readUIMessageStream (no per-chunk clone)', () => {
    it('assembles text exactly as before and yields the live state object', async () => {
        const stream = readUIMessageStream({
            stream: chunkStream([
                { type: 'start', messageId: 'm1' },
                { type: 'text-start', id: 't1' },
                { type: 'text-delta', id: 't1', delta: 'Hello' },
                { type: 'text-delta', id: 't1', delta: ' world' },
                { type: 'text-end', id: 't1' },
                { type: 'finish' },
            ] as UIMessageChunk[]),
        });

        const snapshots: unknown[] = [];
        let last: UIMessage | undefined;
        for await (const message of stream) {
            snapshots.push(message);
            last = message;
        }

        expect(last).toBeDefined();
        expect(last?.parts.find(p => p.type === 'text')?.text).toBe('Hello world');
        expect(snapshots.length).toBeGreaterThan(1);
        // The de-clone contract: every yield is the SAME live object. With the
        // upstream clone in place, each snapshot would be a distinct deep copy.
        for (const snapshot of snapshots) {
            expect(snapshot).toBe(snapshots[0]);
        }
    });

    it('keeps tool parts intact through assembly', async () => {
        const stream = readUIMessageStream({
            stream: chunkStream([
                { type: 'start', messageId: 'm2' },
                { type: 'tool-input-start', toolCallId: 'call-1', toolName: 'Bash' },
                { type: 'tool-input-delta', toolCallId: 'call-1', inputTextDelta: '{"command":"ls"}' },
                { type: 'tool-input-available', toolCallId: 'call-1', toolName: 'Bash', input: { command: 'ls' } },
                { type: 'tool-output-available', toolCallId: 'call-1', output: { stdout: 'file.txt' } },
                { type: 'finish' },
            ] as UIMessageChunk[]),
        });

        let last: UIMessage | undefined;
        for await (const message of stream) last = message;

        const toolPart = last?.parts.find(p => p.type === 'tool-Bash');
        if (!toolPart || !('state' in toolPart) || !('output' in toolPart)) {
            throw new Error('Expected an assembled Bash tool part');
        }
        expect(toolPart?.state).toBe('output-available');
        expect(toolPart?.output).toEqual({ stdout: 'file.txt' });
    });
});
