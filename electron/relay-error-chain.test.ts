import { describe, expect, it } from 'vitest';
import { relayErrorMessage } from './relay-error-chain';

describe('relayErrorMessage', () => {
    it('keeps the cause undici hides behind "terminated"', () => {
        const cause = Object.assign(new Error('other side closed'), { code: 'UND_ERR_SOCKET' });
        const error = new TypeError('terminated', { cause });
        expect(relayErrorMessage(error)).toBe('terminated: other side closed (UND_ERR_SOCKET)');
    });

    it('follows a chain and names a bare code', () => {
        const inner = Object.assign(new Error('read ECONNRESET'), { code: 'ECONNRESET' });
        const error = new TypeError('fetch failed', { cause: inner });
        expect(relayErrorMessage(error)).toBe('fetch failed: read ECONNRESET');
    });

    it('takes non-errors as text', () => {
        expect(relayErrorMessage('boom')).toBe('boom');
        expect(relayErrorMessage(new Error('x', { cause: 'y' }))).toBe('x: y');
        expect(relayErrorMessage(undefined)).toBe('Upstream error');
    });
});
