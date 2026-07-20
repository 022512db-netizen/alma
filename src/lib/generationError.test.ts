import { describe, expect, it } from 'vitest';
import { formatGenerationErrorForDisplay } from './generationError';

describe('formatGenerationErrorForDisplay', () => {
    it('shows provider message, HTTP status, type and code', () => {
        expect(
            formatGenerationErrorForDisplay(
                {
                    error: 'Upstream request failed',
                    providerId: 'opencode-go',
                    model: 'opencode-go:kimi-k3',
                    details: {
                        message: 'Error from provider (Console Go): Provider rate limit exceeded',
                        statusCode: 429,
                        type: 'rate_limit_error',
                        code: 'provider_rate_limit_exceeded',
                    },
                },
                'Generation failed'
            )
        ).toBe(
            'Error from provider (Console Go): Provider rate limit exceeded\nProvider opencode-go · Model kimi-k3 · HTTP 429 · rate_limit_error · provider_rate_limit_exceeded'
        );
    });

    it('states when an SSE failure contains no hidden diagnostics', () => {
        expect(
            formatGenerationErrorForDisplay(
                {
                    error: 'Upstream request failed',
                    providerId: 'opencode-go',
                    model: 'opencode-go:kimi-k3',
                    details: { message: 'Upstream request failed' },
                },
                'Generation failed'
            )
        ).toBe('Upstream request failed\nProvider opencode-go · Model kimi-k3\nThe upstream stream did not provide an HTTP status, error type, or error code.');
    });

    it('keeps legacy flattened errors compatible without exposing request bodies', () => {
        expect(formatGenerationErrorForDisplay('Error: Bad gateway\nrequestBody: {"messages":["private"]}\nstatusCode: 502', 'Generation failed')).toBe(
            'Error: Bad gateway'
        );
    });
});
