import { describe, expect, it } from 'vitest';
import { THINKING_BINDING_DISPLAY_MESSAGE, formatGenerationErrorForDisplay } from './generationError';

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

    it('unwraps a provider error object handed over as the message (Discord: Zikki)', () => {
        expect(
            formatGenerationErrorForDisplay(
                {
                    providerId: 'magpie',
                    model: 'magpie:gpt-6.1-terra',
                    details: {
                        message: JSON.stringify({
                            message: 'This request was flagged.',
                            type: 'invalid_request_error',
                            code: 'misalignment_policy_violation',
                        }),
                    },
                },
                'Generation failed'
            )
        ).toBe('This request was flagged.\nProvider magpie · Model gpt-6.1-terra · invalid_request_error · misalignment_policy_violation');
    });

    it('keeps legacy flattened errors compatible without exposing request bodies', () => {
        expect(formatGenerationErrorForDisplay('Error: Bad gateway\nrequestBody: {"messages":["private"]}\nstatusCode: 502', 'Generation failed')).toBe(
            'Error: Bad gateway'
        );
    });
});

describe('thinking block binding refusal', () => {
    it('is shown in words a user can act on, not the beta-header advice', () => {
        const raw =
            'messages.5.content.0: Invalid signature in thinking block. The block is bound to a different conversation. Remove the block, or set \'thinking.block_binding.prefix_mismatch_behavior\' to "drop_block".';
        expect(formatGenerationErrorForDisplay({ error: raw }, 'fallback')).toBe(THINKING_BINDING_DISPLAY_MESSAGE);
        expect(formatGenerationErrorForDisplay(raw, 'fallback')).toBe(THINKING_BINDING_DISPLAY_MESSAGE);
        expect(formatGenerationErrorForDisplay({ details: { message: raw, statusCode: 400 } }, 'fallback')).toBe(THINKING_BINDING_DISPLAY_MESSAGE);
    });
});
