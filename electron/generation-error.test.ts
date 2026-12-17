import { describe, expect, it } from 'vitest';
import {
    condenseErrorResponseBody,
    describeContextOverflowError,
    isOpaqueRequestRejection,
    toPublicGenerationError,
    isTokenLimitError,
    limitResetAt,
    parseDurationMs,
} from './generation-error';

describe('toPublicGenerationError', () => {
    it('exposes structured OpenAI-compatible provider errors', () => {
        expect(
            toPublicGenerationError({
                name: 'AI_APICallError',
                message: 'Upstream request failed',
                statusCode: 429,
                isRetryable: true,
                data: {
                    error: {
                        message: 'Error from provider (Console Go): Provider rate limit exceeded',
                        type: 'rate_limit_error',
                        code: 'provider_rate_limit_exceeded',
                    },
                },
            })
        ).toEqual({
            message: 'Error from provider (Console Go): Provider rate limit exceeded',
            statusCode: 429,
            type: 'rate_limit_error',
            code: 'provider_rate_limit_exceeded',
            retryable: true,
        });
    });

    it('walks retry error chains and parses response bodies', () => {
        expect(
            toPublicGenerationError({
                message: 'Failed after 3 attempts',
                lastError: {
                    statusCode: 502,
                    responseBody: JSON.stringify({ error: { message: 'Gateway unavailable', type: 'upstream_error', code: 'provider_unavailable' } }),
                },
            })
        ).toMatchObject({
            message: 'Gateway unavailable',
            statusCode: 502,
            type: 'upstream_error',
            code: 'provider_unavailable',
        });
    });

    it('extracts flat SSE errors and the nested provider response in metadata.raw', () => {
        expect(
            toPublicGenerationError({
                name: 'AI_APICallError',
                message: 'Error from provider (Console Go): Upstream request failed',
                type: 'upstream_error',
                code: 'upstream_request_failed',
                metadata: {
                    raw: JSON.stringify({
                        error: {
                            message: 'Kimi service is temporarily overloaded',
                            type: 'provider_error',
                            code: 'provider_overloaded',
                        },
                    }),
                },
            })
        ).toEqual({
            message: 'Kimi service is temporarily overloaded',
            type: 'provider_error',
            code: 'provider_overloaded',
        });
    });

    it('never exposes request data and redacts secrets in raw responses', () => {
        const result = toPublicGenerationError({
            message: 'Bad gateway',
            requestBodyValues: { messages: ['private prompt'] },
            responseHeaders: { authorization: 'Bearer private-token' },
            responseBody: 'authorization: Bearer private-token, api_key="sk-secret"',
        });

        expect(JSON.stringify(result)).not.toContain('private prompt');
        expect(JSON.stringify(result)).not.toContain('private-token');
        expect(JSON.stringify(result)).not.toContain('sk-secret');
        expect(result.responseBody).toContain('[REDACTED]');
    });
});

describe('isTokenLimitError (narrow classification — the compact-loop regression)', () => {
    it('does NOT classify a provider error whose REQUEST body contains context-y phrases', () => {
        // The exact field shape of the Copilot model_not_supported 400 that sent
        // the weekly-cron thread into a compact→retry→fail loop: the outgoing
        // request (prompt) mentions "context window", the error itself does not.
        const err = Object.assign(new Error('The requested model is not supported.'), {
            statusCode: 400,
            responseBody:
                '{"error":{"message":"The requested model is not supported.","code":"model_not_supported","param":"model","type":"invalid_request_error"}}\n',
            data: { error: { message: 'The requested model is not supported.', code: 'model_not_supported' } },
            requestBodyValues: {
                model: 'gpt-5.2',
                messages: [{ role: 'system', content: 'You manage the context window and token limit budgets carefully...' }],
            },
        });
        expect(isTokenLimitError(err)).toBe(false);
    });

    it('classifies real context-overflow errors by message', () => {
        expect(isTokenLimitError(new Error("This model's maximum context length is 128000 tokens"))).toBe(true);
        expect(isTokenLimitError(new Error('Input is too long for requested model'))).toBe(true);
        expect(isTokenLimitError(new Error('Prompt exceeds max length'))).toBe(true);
    });

    it('classifies overflow reported only in the provider responseBody', () => {
        const err = Object.assign(new Error('Bad Request'), {
            responseBody: '{"error":{"code":"context_length_exceeded"}}',
        });
        expect(isTokenLimitError(err)).toBe(true);
    });

    it('walks the cause / lastError chain', () => {
        const inner = new Error('prompt is too long: 250000 tokens > 200000 maximum');
        const outer = Object.assign(new Error('AI_RetryError: Failed after 3 attempts'), { lastError: inner });
        expect(isTokenLimitError(outer)).toBe(true);
    });

    it('ignores stacks and plain unrelated errors', () => {
        const err = new Error('ECONNRESET');
        err.stack = 'Error: ECONNRESET\n    at /app/context window helper.ts:1:1';
        expect(isTokenLimitError(err)).toBe(false);
    });
});

describe('condenseErrorResponseBody (alma-releases#62: readable non-JSON errors)', () => {
    it('collapses an HTML 403 page to a one-liner with title and excerpt', () => {
        const html = `<!DOCTYPE html><html><head><title>403 Forbidden</title><style>body{color:red}</style></head><body><h1>Access denied</h1><p>Request blocked by security policy.</p><script>track()</script></body></html>`;
        const out = condenseErrorResponseBody(html);
        expect(out).toContain('[HTML error page');
        expect(out).toContain('403 Forbidden');
        expect(out).toContain('Access denied');
        expect(out).not.toContain('<html');
        expect(out).not.toContain('track()');
        expect(out).not.toContain('color:red');
    });

    it('leaves normal JSON/text bodies untouched', () => {
        const body = '{"error":{"message":"invalid api key"}}';
        expect(condenseErrorResponseBody(body)).toBe(body);
    });

    it('truncates very long non-HTML bodies with a marker', () => {
        const body = 'x'.repeat(5000);
        const out = condenseErrorResponseBody(body);
        expect(out.length).toBeLessThan(2200);
        expect(out).toContain('[truncated, 5000 bytes total]');
    });
});

describe('describeContextOverflowError (input too large for the model)', () => {
    it('leads with a plain explanation and keeps the technical detail', () => {
        const text = describeContextOverflowError('AI_APICallError: prompt is too long: 250000 tokens > 200000 maximum', {
            model: 'anthropic:claude-sonnet-4-5',
            rejectedTokens: 250000,
        });
        expect(text.startsWith("Your message is too large for claude-sonnet-4-5's context window (about 250,000 tokens).")).toBe(true);
        expect(text).toMatch(/Shorten or split the pasted content/);
        expect(text).toMatch(/larger context window/);
        expect(text).toContain('Details: AI_APICallError: prompt is too long');
    });

    it('says when auto compaction is off and works without model or token count', () => {
        const text = describeContextOverflowError('', { autoCompactEnabled: false });
        expect(text).toContain("the model's context window.");
        expect(text).toContain('Automatic context compaction is turned off.');
        expect(text).not.toContain('Details:');
    });
});

describe('limitResetAt', () => {
    const now = Date.parse('2026-11-15T10:00:00.000Z');
    it('reads Retry-After seconds and dates', () => {
        expect(limitResetAt({ 'retry-after': '90' }, undefined, now)).toBe('2026-11-15T10:01:30.000Z');
        expect(limitResetAt({ 'Retry-After': 'Sun, 15 Nov 2026 11:00:00 GMT' }, undefined, now)).toBe('2026-11-15T11:00:00.000Z');
    });
    it('reads a spent Anthropic budget and OpenAI reset durations', () => {
        expect(
            limitResetAt(
                {
                    'anthropic-ratelimit-tokens-remaining': '0',
                    'anthropic-ratelimit-tokens-reset': '2026-11-15T10:05:00Z',
                    'anthropic-ratelimit-requests-remaining': '40',
                    'anthropic-ratelimit-requests-reset': '2026-11-15T12:00:00Z',
                },
                undefined,
                now
            )
        ).toBe('2026-11-15T10:05:00.000Z');
        expect(
            limitResetAt(
                { 'x-ratelimit-remaining-requests': '0', 'x-ratelimit-reset-requests': '6m0s', 'x-ratelimit-remaining-tokens': '900', 'x-ratelimit-reset-tokens': '2h' },
                undefined,
                now
            )
        ).toBe('2026-11-15T10:06:00.000Z');
    });
    it('reads a Google retryDelay and a Headers object', () => {
        expect(limitResetAt(undefined, '{"error":{"details":[{"retryDelay":"23s"}]}}', now)).toBe('2026-11-15T10:00:23.000Z');
        expect(limitResetAt(new Headers({ 'retry-after-ms': '1500' }), undefined, now)).toBe('2026-11-15T10:00:01.500Z');
    });
    it('returns nothing without a hint', () => {
        expect(limitResetAt({ 'content-type': 'application/json' }, '{}', now)).toBeUndefined();
        expect(parseDurationMs('soon')).toBeUndefined();
        expect(parseDurationMs('1h2m3.5s')).toBe(3_723_500);
    });
    it('rides on the public error', () => {
        const e = toPublicGenerationError({ statusCode: 429, message: 'rate limited', responseHeaders: { 'retry-after': '120' } });
        expect(e.statusCode).toBe(429);
        expect(e.resetAt).toBeDefined();
    });
});

// Discord: 0XF4 — a relay refused a 1 MB thread with HTTP 400 and an empty body.
describe('isOpaqueRequestRejection', () => {
    const apiError = (statusCode: number, message: string, responseBody?: string) =>
        Object.assign(new Error(message), { name: 'AI_APICallError', statusCode, responseBody });

    it('is an empty-body 400 or a 413', () => {
        expect(isOpaqueRequestRejection(apiError(400, 'Bad Request', ''))).toBe(true);
        expect(isOpaqueRequestRejection(apiError(400, 'Bad Request'))).toBe(true);
        expect(isOpaqueRequestRejection(apiError(400, '', '  \n'))).toBe(true);
        expect(isOpaqueRequestRejection(apiError(413, 'Payload Too Large', '<html>nginx</html>'))).toBe(true);
        expect(isOpaqueRequestRejection(new Error('Request Entity Too Large'))).toBe(true);
    });

    it('looks through a retry wrapper and a rebuilt Go error', () => {
        const retry = Object.assign(new Error('Failed after 3 attempts. Last error: Bad Request'), { lastError: apiError(400, 'Bad Request', '') });
        expect(isOpaqueRequestRejection(retry)).toBe(true);
        expect(isOpaqueRequestRejection({ message: 'Bad Request', statusCode: 400 })).toBe(true);
        const tokenLimit = Object.assign(new Error('TOKEN_LIMIT_ERROR'), { originalError: apiError(400, 'Bad Request', '') });
        expect(isOpaqueRequestRejection(tokenLimit)).toBe(true);
    });

    it('is not a 400 that says what is wrong, or another status', () => {
        expect(isOpaqueRequestRejection(apiError(400, 'model_not_supported', '{"error":{"code":"model_not_supported"}}'))).toBe(false);
        expect(isOpaqueRequestRejection(apiError(400, 'Invalid schema for function Bash'))).toBe(false);
        expect(isOpaqueRequestRejection(apiError(401, 'Unauthorized', ''))).toBe(false);
        expect(isOpaqueRequestRejection(apiError(500, 'Internal Server Error', ''))).toBe(false);
        expect(isOpaqueRequestRejection(new Error('fetch failed'))).toBe(false);
        expect(isOpaqueRequestRejection(undefined)).toBe(false);
    });

    it('says the size limit was inferred when the provider gave no reason', () => {
        const text = describeContextOverflowError('Bad Request', { model: 'fox:gpt-6.2-astra', rejectedTokens: 280_000, inferred: true });
        expect(text).toContain('without giving a reason (about 280,000 tokens)');
        expect(text).toContain("most likely too large for gpt-6.2-astra's context window");
        expect(text).toContain('Details: Bad Request');
    });
});
