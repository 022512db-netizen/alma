/**
 * A failed subagent has to leave evidence behind.
 *
 * The reported case: a task died on its tenth tool call and the entire record
 * of it was `"error": "An error occurred."` — no name, no stack, no last tool
 * call, and no log file. The only way to guess at a cause was to line the
 * timestamp up against whatever else happened to be monitored at the time.
 *
 * `describeFailure` is where "what do we know about this failure" is decided,
 * so this is where the answer gets pinned down.
 */

import { describe, expect, it } from 'vitest';
import { describeFailure, formatCauseChain } from './taskManager';

describe('describeFailure', () => {
    it('keeps the error name and stack, which the old record threw away', () => {
        const err = new TypeError('Cannot read properties of undefined');
        const { failure, message, isAbort } = describeFailure(err);

        expect(message).toBe('Cannot read properties of undefined');
        expect(failure.name).toBe('TypeError');
        expect(failure.stack).toContain('TypeError');
        expect(isAbort).toBe(false);
    });

    it("says the detail was lost when the SDK's placeholder is all that arrived", () => {
        // Passing this through verbatim is what made the failure undiagnosable:
        // it reads like a description and is actually the absence of one.
        const { message, failure } = describeFailure(new Error('An error occurred.'));

        expect(message).not.toBe('An error occurred.');
        expect(message).toMatch(/no detail/i);
        expect(message).toMatch(/lastToolCall|task log/i);
        expect(failure.name).toBe('Error');
    });

    it('carries the tool call the agent died in, and how far it got', () => {
        const { failure } = describeFailure(new Error('socket hang up'), {
            lastToolCall: { name: 'Read', state: 'output-error', input: { path: '/deep/tree/file.ts' }, output: 'EMFILE: too many open files' },
            toolCallCount: 10,
        });

        expect(failure.toolCallCount).toBe(10);
        expect(failure.lastToolCall?.name).toBe('Read');
        expect(failure.lastToolCall?.state).toBe('output-error');
        expect(failure.lastToolCall?.input).toContain('/deep/tree/file.ts');
        expect(failure.lastToolCall?.output).toContain('EMFILE');
    });

    it('truncates tool payloads rather than pasting a whole file into the record', () => {
        const { failure } = describeFailure(new Error('boom'), {
            lastToolCall: { name: 'Write', input: 'x'.repeat(5000) },
        });

        expect(failure.lastToolCall?.input?.length).toBeLessThan(500);
        expect(failure.lastToolCall?.input?.endsWith('…')).toBe(true);
    });

    it('reports a stop as a stop, not as a crash', () => {
        const abort = new Error('The operation was aborted');
        abort.name = 'AbortError';
        const { message, isAbort } = describeFailure(abort);

        expect(isAbort).toBe(true);
        expect(message).toBe('Generation stopped');
    });

    it("surfaces undici's cause chain — 'terminated' alone is undiagnosable (0.0.973 field report)", () => {
        const socketErr = Object.assign(new Error('other side closed'), { name: 'SocketError', code: 'UND_ERR_SOCKET' });
        const terminated = new TypeError('terminated');
        (terminated as Error & { cause?: unknown }).cause = socketErr;

        const { message } = describeFailure(terminated);
        expect(message).toContain('terminated');
        expect(message).toContain('SocketError');
        expect(message).toContain('UND_ERR_SOCKET');
        expect(message).toContain('other side closed');
    });

    it('formatCauseChain walks nested causes and stops at depth', () => {
        const level3 = Object.assign(new Error('root'), { code: 'E_ROOT' });
        const level2 = Object.assign(new Error('mid'), { cause: level3 });
        const level1 = Object.assign(new Error('top'), { cause: level2 });
        const chain = formatCauseChain(level1);
        expect(chain).toContain('mid');
        expect(chain).toContain('[E_ROOT]: root');
        expect(formatCauseChain(new Error('no cause'))).toBe('');
    });

    it('handles a non-Error being thrown without inventing a message', () => {
        expect(describeFailure('plain string failure').message).toBe('plain string failure');
        expect(describeFailure(undefined).message).toBe('Unknown error occurred');
        expect(describeFailure({ weird: true }).failure.name).toBe('object');
    });
});
