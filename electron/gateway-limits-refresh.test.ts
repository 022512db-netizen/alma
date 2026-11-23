import { describe, expect, it, vi } from 'vitest';

vi.mock('./database-sqlite', () => ({ databaseService: {} }));
vi.mock('./network', () => ({ networkFetch: vi.fn() }));

import { applyGatewayLimits, gatewayModelsUrls } from './gateway-limits-refresh';

describe('applyGatewayLimits', () => {
    it('moves a stored window to what the gateway reports now', () => {
        const stored = [
            {
                id: 'codex/gpt-6.1-sol',
                name: 'codex/gpt-6.1-sol',
                capabilities: { contextWindow: 1_050_000, reasoning: true },
                capabilityOverrides: { vision: true },
            },
        ];
        const next = applyGatewayLimits(stored, [{ id: 'codex/gpt-6.1-sol', context_window: 500_000, max_output_tokens: 128_000 }]);
        expect(next?.[0].capabilities).toEqual({ contextWindow: 500_000, maxOutputTokens: 128_000, reasoning: true });
        // the user's own settings stay as they are
        expect(next?.[0].capabilityOverrides).toEqual({ vision: true });
    });

    it('changes nothing when the gateway agrees or says nothing', () => {
        const stored = [
            { id: 'a', name: 'a', capabilities: { contextWindow: 272_000 } },
            { id: 'b', name: 'b', capabilities: { contextWindow: 200_000 } },
        ];
        expect(applyGatewayLimits(stored, [{ id: 'a', context_window: 272_000 }, { id: 'b' }, { id: 'c', context_window: 1 }])).toBeNull();
    });

    it('fills in a window a model was stored without', () => {
        const next = applyGatewayLimits([{ id: 'm', name: 'm' }], [{ id: 'm', context_length: 400_000 }]);
        expect(next?.[0].capabilities).toEqual({ contextWindow: 400_000 });
    });

    it('ignores nonsense values', () => {
        const stored = [{ id: 'm', name: 'm', capabilities: { contextWindow: 128_000 } }];
        expect(applyGatewayLimits(stored, [{ id: 'm', context_window: 0, max_output_tokens: -1 }, null, 'x'])).toBeNull();
    });
});

describe('gatewayModelsUrls', () => {
    it('tries /v1/models for a custom provider without a version prefix', () => {
        expect(gatewayModelsUrls({ type: 'custom', baseURL: 'http://127.0.0.1:3425/' })).toEqual([
            'http://127.0.0.1:3425/models',
            'http://127.0.0.1:3425/v1/models',
        ]);
        expect(gatewayModelsUrls({ type: 'openai', baseURL: 'http://127.0.0.1:3425/v1' })).toEqual(['http://127.0.0.1:3425/v1/models']);
        expect(gatewayModelsUrls({ type: 'openai', baseURL: '' })).toEqual([]);
    });
});
