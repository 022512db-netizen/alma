import { describe, expect, it } from 'vitest';
import { fatalProviderError, usageLimitResetFromText } from './retry-classify';

describe('fatalProviderError', () => {
    it('a refused connection under fetch failed', () => {
        const e = new TypeError('fetch failed');
        (e as any).cause = Object.assign(new Error('connect ECONNREFUSED 127.0.0.1:7890'), { code: 'ECONNREFUSED' });
        expect(fatalProviderError(e)).toBe('unreachable');
    });
    it("Go's refused dial", () => {
        expect(fatalProviderError(new Error('Failed after 3 attempts. Last error: Cannot connect to API: dial tcp 127.0.0.1:7777: connect: connection refused'))).toBe('unreachable');
    });
    it('the usage limit Sloan hit', () => {
        const e = Object.assign(new Error('The usage limit has been reached (not asked again before 03:50 UTC-5)'), { statusCode: 429 });
        expect(fatalProviderError(e)).toBe('usage-limit');
        expect(usageLimitResetFromText(e.message, Date.parse('2026-11-22T06:00:00Z'))).toBe('2026-11-22T08:50:00.000Z');
    });
    it('a RetryError whose last attempt was a 401', () => {
        const e = Object.assign(new Error('Failed after 3 attempts'), { lastError: Object.assign(new Error('Unauthorized'), { statusCode: 401 }) });
        expect(fatalProviderError(e)).toBe('client');
    });
    it('a 429 that is a spent usage limit', () => {
        const e = Object.assign(new Error('You have reached your usage limit. Try again before 18:00 UTC+8.'), { statusCode: 429 });
        expect(fatalProviderError(e)).toBe('usage-limit');
    });
    it('insufficient_quota in the body', () => {
        expect(fatalProviderError(Object.assign(new Error('429'), { statusCode: 429, responseBody: '{"error":{"code":"insufficient_quota"}}' }))).toBe('usage-limit');
    });
    it('retries what may pass', () => {
        expect(fatalProviderError(Object.assign(new Error('Too Many Requests'), { statusCode: 429 }))).toBeNull();
        expect(fatalProviderError(Object.assign(new Error('Client Closed Request'), { statusCode: 499 }))).toBeNull();
        expect(fatalProviderError(Object.assign(new Error('Bad gateway'), { statusCode: 502 }))).toBeNull();
        expect(fatalProviderError(Object.assign(new Error('Request timeout'), { statusCode: 408 }))).toBeNull();
        expect(fatalProviderError(Object.assign(new Error('read ECONNRESET'), { code: 'ECONNRESET' }))).toBeNull();
        expect(fatalProviderError(new Error('STREAM_INACTIVITY_TIMEOUT'))).toBeNull();
        expect(fatalProviderError(Object.assign(new Error('Floating point NaN (not-a-number) is detected'), { statusCode: 400 }))).toBeNull();
    });
});

describe('usageLimitResetFromText', () => {
    const now = Date.parse('2026-11-22T06:00:00Z'); // 14:00 at UTC+8
    it('a clock time later today', () => {
        expect(usageLimitResetFromText('Try again before 18:00 UTC+8.', now)).toBe('2026-11-22T10:00:00.000Z');
    });
    it('a clock time already past rolls to tomorrow', () => {
        expect(usageLimitResetFromText('try again after 9:30 UTC+8', now)).toBe('2026-11-23T01:30:00.000Z');
    });
    it('12-hour clock and a negative offset', () => {
        expect(usageLimitResetFromText('resets at 3:00 PM (UTC-5)', now)).toBe('2026-11-22T20:00:00.000Z');
    });
    it('a full date', () => {
        expect(usageLimitResetFromText('limit lifts after 2026-11-23 02:00 UTC', now)).toBe('2026-11-23T02:00:00.000Z');
    });
    it('relative duration, Retry-After, and IANA timezone', () => {
        expect(usageLimitResetFromText('rate limit reached, resets in 2h 15m', now)).toBe('2026-11-22T08:15:00.000Z');
        expect(usageLimitResetFromText('Retry-After: 120', now)).toBe('2026-11-22T06:02:00.000Z');
        expect(usageLimitResetFromText('resets 11:30am (America/Los_Angeles)', now)).toBe('2026-11-22T19:30:00.000Z');
    });
    it('nothing written', () => {
        expect(usageLimitResetFromText('rate limited', now)).toBeUndefined();
    });
});
