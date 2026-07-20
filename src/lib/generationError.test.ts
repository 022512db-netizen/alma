import { describe, expect, it } from 'vitest';
import { formatGenerationErrorForDisplay } from './generationError';

describe('formatGenerationErrorForDisplay', () => {
    it('shows provider message, HTTP status, type and code', () => {
        expect(
            formatGenerationErrorForDisplay(
                {
                    error: 'Upstream request failed',
                    details: {
                        message: 'Error from provider (Console Go): Provider rate limit exceeded',
                        statusCode: 429,
                        type: 'rate_limit_error',
                        code: 'provider_rate_limit_exceeded',
                    },
                },
                'Generation failed'
            )
        ).toBe('Error from provider (Console Go): Provider rate limit exceeded\nHTTP 429 · rate_limit_error · provider_rate_limit_exceeded');
    });

    it('keeps legacy flattened errors compatible without exposing request bodies', () => {
        expect(formatGenerationErrorForDisplay('Error: Bad gateway\nrequestBody: {"messages":["private"]}\nstatusCode: 502', 'Generation failed')).toBe(
            'Error: Bad gateway'
        );
    });
});
