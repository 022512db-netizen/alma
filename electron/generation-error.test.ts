import { describe, expect, it } from 'vitest';
import { toPublicGenerationError, isTokenLimitError } from './generation-error';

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
