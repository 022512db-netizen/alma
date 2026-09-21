import { describe, expect, it } from 'vitest';
import { isStreamTerminationError } from './stream-termination';

describe('isStreamTerminationError', () => {
    it('matches the bare undici body termination', () => {
        expect(isStreamTerminationError(new TypeError('terminated'))).toBe(true);
    });

    it('finds the socket error buried in the cause chain', () => {
        const socket = Object.assign(new Error('other side closed'), { code: 'UND_ERR_SOCKET' });
        const outer = new TypeError('fetch body failed');
        (outer as { cause?: unknown }).cause = new Error('wrapped', { cause: socket });
        expect(isStreamTerminationError(outer)).toBe(true);
    });

    it('matches by code when the message says nothing', () => {
        expect(isStreamTerminationError(Object.assign(new Error('read'), { code: 'ECONNRESET' }))).toBe(true);
    });

    it('leaves aborts, model errors and non-errors alone', () => {
        expect(isStreamTerminationError(new DOMException('This operation was aborted', 'AbortError'))).toBe(false);
        expect(isStreamTerminationError(new Error('Invalid request: messages[0] is empty'))).toBe(false);
        expect(isStreamTerminationError('terminated')).toBe(false);
        expect(isStreamTerminationError(null)).toBe(false);
    });

    it('stops walking a cyclic cause chain', () => {
        const e = new Error('boom');
        (e as { cause?: unknown }).cause = e;
        expect(isStreamTerminationError(e)).toBe(false);
    });
});
