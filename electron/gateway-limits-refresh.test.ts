import { describe, expect, it, vi } from 'vitest';

vi.mock('./database-sqlite', () => ({ databaseService: {} }));
vi.mock('./network', () => ({ networkFetch: vi.fn() }));

import type { StoredProviderModel } from './database-schema';
import { applyGatewayLimits, dropGoneMagpieModels, gatewayModelsUrls } from './gateway-limits-refresh';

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

    it('stores the Fast tier a gateway now lists for a model added before tiers were read', () => {
        const stored = [{ id: 'codex/gpt-6.2-sol', name: 'GPT-6.2 Sol', capabilities: { contextWindow: 272_000, reasoning: true } }];
        const item = { id: 'codex/gpt-6.2-sol', context_window: 272_000, service_tiers: [{ id: 'priority', name: 'Fast' }] };
        const next = applyGatewayLimits(stored, [item]);
        expect(next?.[0].capabilities).toEqual({ contextWindow: 272_000, reasoning: true, serviceTiers: ['priority'] });
        // once stored, the same list changes nothing
        expect(applyGatewayLimits(next!, [item])).toBeNull();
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

describe('applyGatewayLimits apiFormats', () => {
    // X: @NotForPenny — a custom gateway's models follow the API it passes through for them.
    const stored: StoredProviderModel[] = [
        { id: 'r', name: 'R', capabilities: { contextWindow: 1000 } },
        { id: 'gone', name: 'gone', apiFormat: 'openai-responses', capabilities: {} },
        { id: 'a', name: 'A', apiFormat: 'anthropic' },
        { id: 'c', name: 'C', capabilities: { contextWindow: 5 } },
    ];
    const items = [
        { id: 'r', native_endpoints: ['/v1/responses'] },
        { id: 'gone', native_endpoints: ['/v1/chat/completions'] },
        { id: 'a' },
        { id: 'c', context_window: 9, native_endpoints: ['/v1/chat/completions', '/v1/responses'] },
    ];
    it('leaves apiFormat alone unless asked', () => {
        expect(applyGatewayLimits(stored, items.slice(0, 3))).toBeNull();
    });
    it('sets Responses where the gateway passes it through and drops it where it no longer does', () => {
        const next = applyGatewayLimits(stored, items, true);
        expect(next).toEqual([
            { id: 'r', name: 'R', capabilities: { contextWindow: 1000 }, apiFormat: 'openai-responses' },
            { id: 'gone', name: 'gone', capabilities: {} },
            { id: 'a', name: 'A', apiFormat: 'anthropic' },
            { id: 'c', name: 'C', capabilities: { contextWindow: 9 } },
        ]);
        expect(applyGatewayLimits(next!, items, true)).toBeNull();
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

describe('dropGoneMagpieModels', () => {
    const stored = [
        { id: 'm1', name: 'M1' },
        { id: 'gone', name: 'Gone' },
        { id: 'mine', name: 'Mine', isManual: true },
    ] as StoredProviderModel[];

    it('drops the models Magpie stopped listing, keeping those added by hand (Discord: xiaoyumuxi)', () => {
        expect(dropGoneMagpieModels(stored, [{ id: 'm1' }])?.map(m => m.id)).toEqual(['m1', 'mine']);
    });

    it('drops nothing on an empty list, or when every model is still listed', () => {
        expect(dropGoneMagpieModels(stored, [])).toBeNull();
        expect(dropGoneMagpieModels(stored, [{ id: 'm1' }, { id: 'gone' }])).toBeNull();
    });
});
