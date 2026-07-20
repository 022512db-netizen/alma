import { describe, expect, it } from 'vitest';
import { toPublicGenerationError } from './generation-error';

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
